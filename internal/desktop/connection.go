package desktop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
)

const (
	// connectTimeout bounds starting a local server or reaching a remote one.
	connectTimeout = 30 * time.Second
	// interactiveTimeout bounds connecting when the user chose a server, and
	// the transport may ask them questions first.
	interactiveTimeout = 3 * time.Minute
	// callWait is how long a call waits for a connection in progress.
	callWait = 15 * time.Second
	// callTimeout bounds one call. Long operations run as jobs instead.
	callTimeout = 5 * time.Minute

	connectionEvent = "connection:changed"
)

// Target is a saved server: the transport that reaches it, and that
// transport's settings for it (docs/plugins/desktop-api.md, "Transports").
type Target struct {
	ID string `json:"id"`
	// Transport is "local" for this computer, where the app starts its own
	// server, or a plugin on this computer that contributes core.transport.
	Transport string `json:"transport"`
	Label     string `json:"label,omitempty"`
	// Settings are the transport's own, such as the SSH host. Only the
	// transport reads them.
	Settings json.RawMessage `json:"settings,omitempty"`
}

const localTransport = "local"

// thisComputer is the server on this computer, which is always there.
var thisComputer = Target{ID: localTransport, Transport: localTransport}

func (t Target) isThisComputer() bool { return t.Transport == localTransport }

func (t Target) label() string {
	if t.isThisComputer() {
		return "this computer"
	}
	return cmp.Or(t.Label, t.ID)
}

// ConnectionState is what the UI shows about the connection.
type ConnectionState struct {
	Target Target `json:"target"`
	Label  string `json:"label"`
	// Local is whether the connected server's host is this computer, so its
	// folders and commands are this computer's.
	Local bool `json:"local"`
	// Status is connecting, connected or disconnected.
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// ServerVersion and ServerHost describe the connected server.
	ServerVersion string `json:"serverVersion,omitempty"`
	ServerHost    string `json:"serverHost,omitempty"`
	// Update is set when the connected server runs another build than the
	// app, which it may not be able to use until one is updated.
	Update *ServerUpdate `json:"update,omitempty"`
	// RestartPending is set while the server on this computer runs the app's
	// previous build because jobs are running on it. It restarts with this
	// build once they end.
	RestartPending bool `json:"restartPending,omitempty"`
}

// Conn is the app's connection to its server. It reconnects when the
// connection drops, and passes the server's events on.
type Conn struct {
	appDir string
	// onEvent receives each server event, decoded into the type the server sent.
	onEvent func(serverSession, string, any)
	// onState receives each change to the connection.
	onState func(ConnectionState)
	// plugins are this computer's, whose desktop parts serve some of the UI's
	// plugin calls and supply transports.
	plugins   *clientPlugins
	transport func(ctx context.Context, id string) (transport, error)

	// cancelMu guards cancelSelect, which cancels connecting to the server
	// the user chose.
	cancelMu     sync.Mutex
	cancelSelect context.CancelFunc

	switchMu sync.Mutex
	mu       sync.Mutex
	target   Target
	client   *serverSession
	// Includes stopped plugins so a late initial snapshot cannot overwrite
	// an event that arrived while the list was being loaded.
	serverPlugins map[string]bool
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
	c.transport = func(ctx context.Context, id string) (transport, error) {
		if c.plugins == nil {
			return nil, fmt.Errorf("the %s plugin isn't running on this computer", id)
		}
		return c.plugins.transport(ctx, id)
	}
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
				c.serverPlugins = make(map[string]bool)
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
		if client.state.RestartPending {
			go c.restartWhenIdle(ctx, client)
		}
		if c.plugins != nil && !client.state.Update.blocks() {
			go c.loadServerPlugins(ctx, client)
		}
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
			c.disconnectPlugins()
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
	timeout := interactiveTimeout
	if target.isThisComputer() {
		target, timeout = thisComputer, connectTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c.setCancelSelect(cancel)
	defer c.setCancelSelect(nil)
	probe, err := c.dialSession(ctx, target, true)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("The connection timed out. Check that the server is online and complete any sign-in prompts when you reconnect.")
		}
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
		c.disconnectPlugins()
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

func (c *Conn) setCancelSelect(cancel context.CancelFunc) {
	c.cancelMu.Lock()
	defer c.cancelMu.Unlock()
	c.cancelSelect = cancel
}

// cancelConnecting stops connecting to the server the user chose.
func (c *Conn) cancelConnecting() {
	c.cancelMu.Lock()
	defer c.cancelMu.Unlock()
	if c.cancelSelect != nil {
		c.cancelSelect()
	}
}

func (c *Conn) dialSession(ctx context.Context, target Target, interactive bool) (*serverSession, error) {
	session := &serverSession{appDir: c.appDir}
	onEvent := func(name string, data json.RawMessage) { c.deliver(session, name, data) }
	var (
		client *rpc.Client
		err    error
	)
	session.state.Local = target.isThisComputer()
	restartPending := false
	if session.state.Local {
		client, restartPending, err = c.dialLocal(ctx, onEvent)
	} else {
		session.transport, session.state.Local, client, err = c.dialTransport(ctx, target, interactive, onEvent)
	}
	if err != nil {
		return nil, err
	}
	hello := client.Hello()
	session.Client = client
	session.state = ConnectionState{Target: target, Label: target.label(), Local: session.state.Local, Status: "connected", ServerVersion: hello.Version, ServerHost: hello.Host, Update: serverUpdate(target, hello, server.ReleaseVersion()), RestartPending: restartPending}
	return session, nil
}

// dialTransport connects to a saved server through its transport, and
// reports whether its host is this computer.
func (c *Conn) dialTransport(ctx context.Context, target Target, interactive bool, onEvent func(string, json.RawMessage)) (transport, bool, *rpc.Client, error) {
	tr, err := c.transport(ctx, target.Transport)
	if err != nil {
		return nil, false, nil, err
	}
	local, err := tr.IsLocal(ctx, target.Settings)
	if err == nil && !local {
		err = checkSecure(target, tr.Security())
	}
	if err != nil {
		return nil, false, nil, err
	}
	client, err := tr.Connect(ctx, target.Settings, interactive, onEvent)
	return tr, local, client, err
}

// retryIfDisconnected reconnects now when the connection is waiting to retry.
func (c *Conn) retryIfDisconnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Status == "disconnected" {
		c.wake()
	}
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
	// transport reached the server; nil for the server on this computer.
	transport transport
}

// editorAddress returns where the editor opens this server's folders: "" on
// this computer, where it opens them itself, and otherwise the address the
// server's transport gives, or an error when it gives none.
func (s serverSession) editorAddress(ctx context.Context, id string) (string, error) {
	if s.state.Local {
		return "", nil
	}
	address, err := s.transport.EditorAddress(ctx, s.state.Target.Settings, id)
	if err == nil && address == "" {
		err = errors.New("this connection can't open an editor")
	}
	return address, err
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

// loadServerPlugins seeds the desktop host with plugins already running
// when this session connected. Later changes arrive as plugin.state events.
func (c *Conn) loadServerPlugins(ctx context.Context, session *serverSession) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	var plugins []server.PluginInfo
	if err := session.Call(ctx, "PluginService.List", &plugins); err != nil {
		log.Printf("List server plugins: %v", err)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != session {
		return
	}
	for _, p := range plugins {
		if _, seen := c.serverPlugins[p.ID]; !seen {
			c.serverPlugins[p.ID] = p.State == host.Running
		}
	}
	c.plugins.host.ServerPlugins(c.serverPlugins)
}

// disconnectPlugins is called under mu before changing or losing servers.
func (c *Conn) disconnectPlugins() {
	if c.plugins != nil {
		c.plugins.host.ServerPlugins(nil)
	}
	c.serverPlugins = nil
}

// deliver decodes an event into the type the server sent and passes it on. An
// event the core does not define is a plugin's, which the app cannot type, so
// it goes on as the JSON it arrived in.
func (c *Conn) deliver(session *serverSession, name string, raw json.RawMessage) {
	var data any = raw
	if zero, ok := server.EventData[name]; ok {
		v := reflect.New(reflect.TypeOf(zero))
		if err := json.Unmarshal(raw, v.Interface()); err != nil {
			log.Printf("Server event %s could not be read: %v", name, err)
			return
		}
		data = v.Elem().Interface()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != session {
		return
	}
	if status, ok := data.(host.Status); ok && c.plugins != nil && !session.state.Update.blocks() {
		c.serverPlugins[status.Plugin] = status.State == host.Running
		c.plugins.host.ServerPlugins(c.serverPlugins)
	}
	if c.onEvent != nil {
		c.onEvent(*session, name, data)
	}
}
