package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

const (
	// connectTimeout bounds starting a local server.
	connectTimeout = 30 * time.Second
	// callWait is how long a call waits for a connection in progress.
	callWait = 15 * time.Second
	// callTimeout bounds one call. Long operations run as jobs instead.
	callTimeout = 5 * time.Minute

	connectionEvent = "connection:changed"
)

// Target is the server the app connects to. It runs on this computer.
type Target struct {
	// Kind is "local".
	Kind string `json:"kind"`
}

func (t Target) label() string { return "this computer" }

func (t Target) validate() error {
	switch t.Kind {
	case "", "local":
		return nil
	}
	return fmt.Errorf("unknown connection kind %q", t.Kind)
}

// ConnectionState is what the UI shows about the connection.
type ConnectionState struct {
	Target Target `json:"target"`
	Label  string `json:"label"`
	// Status is connecting, connected or disconnected.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// ServerVersion and ServerHost describe the connected server.
	ServerVersion string `json:"serverVersion,omitempty"`
	ServerHost    string `json:"serverHost,omitempty"`
}

// Conn is the app's connection to its server. It reconnects when the
// connection drops, and passes the server's events on.
type Conn struct {
	appDir string
	// onEvent receives each server event, decoded into the type the server sent.
	onEvent func(serverSession, string, any)
	// onState receives each change to the connection.
	onState func(ConnectionState)

	switchMu sync.Mutex
	mu       sync.Mutex
	target   Target
	client   *serverSession
	// An explicitly connected client has already passed the handshake.
	next  *serverSession
	state ConnectionState
	// ready is closed when a connection attempt finishes.
	ready chan struct{}
	// retarget wakes the connection loop to connect somewhere else, or retry now.
	retarget chan struct{}
	// Cancel the current handshake when a different server has been selected.
	attemptCancel context.CancelFunc
	// A retarget may finish while the reconnection loop is dialing.
	epoch uint64
}

func newConn(appDir string) *Conn {
	s := loadClientSettings(appDir)
	c := &Conn{appDir: appDir, target: s.Server, ready: make(chan struct{}), retarget: make(chan struct{}, 1)}
	c.state = ConnectionState{Target: s.Server, Label: s.Server.label(), Status: "connecting"}
	return c
}

func (c *Conn) Start(ctx context.Context) { go c.loop(ctx) }

func (c *Conn) State() ConnectionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// setState publishes a state change while holding mu, in the same order as
// changes to the selected target and active client.
func (c *Conn) setState(st ConnectionState) {
	c.state = st
	if c.onState != nil {
		c.onState(st)
	}
}

func (c *Conn) loop(ctx context.Context) {
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.next != nil {
			c.next.Close()
			c.next = nil
		}
	}()
	backoff := time.Second
	for ctx.Err() == nil {
		c.mu.Lock()
		target := c.target
		client := c.next
		c.next = nil
		select {
		case <-c.retarget:
		default:
		}
		attempt, cancel := context.WithTimeout(ctx, connectTimeout)
		c.attemptCancel = cancel
		c.epoch++
		epoch := c.epoch
		c.setState(ConnectionState{Target: target, Label: target.label(), Status: "connecting"})
		c.mu.Unlock()

		var err error
		if client == nil || client.Err() != nil {
			client, err = c.dialSession(attempt, target, false)
		}
		cancel()

		c.mu.Lock()
		c.attemptCancel = nil
		stale := c.epoch != epoch
		if !stale && ctx.Err() == nil {
			if err == nil {
				c.client = client
				c.setState(client.state)
			} else {
				c.setState(ConnectionState{Target: target, Label: target.label(), Status: "disconnected", Error: err.Error()})
			}
		}
		close(c.ready)
		c.ready = make(chan struct{})
		c.mu.Unlock()

		if stale || ctx.Err() != nil {
			if client != nil {
				client.Close()
			}
			continue
		}
		if err != nil {
			log.Printf("Connect to the server on %s: %v", target.label(), err)
			select {
			case <-ctx.Done():
				return
			case <-c.retarget:
				backoff = time.Second
			case <-time.After(backoff):
				backoff = min(backoff*2, 30*time.Second)
			}
			continue
		}

		backoff = time.Second
		// Anything shown may have changed while the app was away.
		c.deliver(client, server.ConfigChangedEvent, json.RawMessage("true"))

		select {
		case <-client.Done():
			log.Printf("Lost the server on %s: %v", target.label(), client.Err())
		case <-c.retarget:
		case <-ctx.Done():
		}
		client.Close()
		c.mu.Lock()
		if c.client == client {
			c.client = nil
		}
		c.mu.Unlock()
	}
}

// Use switches to another server. It returns once that server answered, or
// with the reason it could not be reached, leaving the current one in use.
func (c *Conn) Use(target Target) error {
	return c.selectServer(func(clientSettings) (Target, error) { return target, nil })
}

func (c *Conn) selectServer(selectTarget func(clientSettings) (Target, error)) error {
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	settings, err := readClientSettings(c.appDir)
	if err != nil {
		return err
	}
	target, err := selectTarget(settings)
	if err != nil {
		return err
	}
	target.Kind = strings.TrimSpace(target.Kind)
	if err := target.validate(); err != nil {
		return err
	}
	target = Target{Kind: "local"}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	probe, err := c.dialSession(ctx, target, true)
	if err != nil {
		return err
	}
	settings.Server = target
	if err := settings.save(c.appDir); err != nil {
		probe.Close()
		return err
	}
	c.mu.Lock()
	c.target = target
	c.epoch++
	if c.attemptCancel != nil {
		c.attemptCancel()
	}
	if c.client != nil {
		c.client.Close()
		c.client = nil
	}
	if c.next != nil {
		c.next.Close()
	}
	c.next = probe
	c.setState(ConnectionState{Target: target, Label: target.label(), Status: "connecting"})
	c.wake()
	c.mu.Unlock()
	return nil
}

func (c *Conn) dialSession(ctx context.Context, target Target, interactive bool) (*serverSession, error) {
	session := &serverSession{appDir: c.appDir}
	client, err := c.dial(ctx, target, interactive, func(name string, data json.RawMessage) {
		c.deliver(session, name, data)
	})
	if err != nil {
		return nil, err
	}
	hello := client.Hello()
	session.Client = client
	session.state = ConnectionState{Target: target, Label: target.label(), Status: "connected", ServerVersion: hello.Version, ServerHost: hello.Host}
	return session, nil
}

func (c *Conn) wake() {
	select {
	case c.retarget <- struct{}{}:
	default:
	}
}

// A desktop action can keep the session that supplied its path, command or approval.
type endpoint interface {
	current(context.Context) (serverSession, error)
	State() ConnectionState
}

type serverSession struct {
	*rpc.Client
	state  ConnectionState
	appDir string
}

func (s serverSession) State() ConnectionState                         { return s.state }
func (s serverSession) current(context.Context) (serverSession, error) { return s, s.Err() }

// current returns the connected client, waiting a little for a connection in
// progress.
func (c *Conn) current(ctx context.Context) (serverSession, error) {
	timer := time.NewTimer(callWait)
	defer timer.Stop()
	for {
		c.mu.Lock()
		client, st, ready := c.client, c.state, c.ready
		c.mu.Unlock()
		if client != nil && client.Err() == nil {
			return *client, nil
		}
		if st.Status == "disconnected" && st.Error != "" {
			return serverSession{}, fmt.Errorf("not connected to the server on %s: %s", st.Label, st.Error)
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return serverSession{}, ctx.Err()
		case <-timer.C:
			return serverSession{}, fmt.Errorf("still connecting to the server on %s", st.Label)
		}
	}
}

func callServer(c endpoint, method string, result any, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return callServerContext(ctx, c, method, result, args...)
}

func callServerContext(ctx context.Context, c endpoint, method string, result any, args ...any) error {
	client, err := c.current(ctx)
	if err != nil {
		return err
	}
	return client.Call(ctx, method, result, args...)
}

// deliver decodes an event into the type the server sent and passes it on.
func (c *Conn) deliver(session *serverSession, name string, raw json.RawMessage) {
	zero, ok := server.EventData[name]
	if !ok {
		log.Printf("Ignoring unknown server event %q", name)
		return
	}
	v := reflect.New(reflect.TypeOf(zero))
	if err := json.Unmarshal(raw, v.Interface()); err != nil {
		log.Printf("Server event %s could not be read: %v", name, err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == session && c.onEvent != nil {
		c.onEvent(*session, name, v.Elem().Interface())
	}
}

func (c *Conn) dial(ctx context.Context, t Target, interactive bool, onEvent func(string, json.RawMessage)) (*rpc.Client, error) {
	return c.dialLocal(ctx, onEvent)
}
