// Package pluginsdk is what a plugin's server and desktop parts are built
// with: it connects to the core, or to the desktop app, runs the handshake
// (docs/plugins/protocol.md), serves the plugin's methods and tools, and gives
// the plugin its settings, events, the core API (server parts only) and slog
// logging. The protocol itself is language-neutral; this is
// the Go side of it.
//
//	//go:embed plugin.json
//	var manifest pluginsdk.EmbeddedManifest
//
//	func main() {
//	    p := manifest.New()
//	    p.Register(&Hello{p})
//	    p.Main()
//	}
package pluginsdk

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// RPCError preserves the host's error code and data across a forwarding plugin.
type RPCError = rpc.Error

const (
	CodeNotAllowed       = rpc.CodeNotAllowed
	SettingsChangedEvent = protocol.SettingsChangedEvent
)

// Plugin is the server or desktop part of one plugin.
type Plugin struct {
	// Core calls the core API.
	Core *Core

	id, version string
	srv         *rpc.Server
	stop        context.CancelFunc

	mu        sync.Mutex
	settings  json.RawMessage
	handlers  map[string]func(json.RawMessage)
	watched   []string
	onConnect []func(ctx context.Context) error
	jobs      map[string]context.CancelFunc // RunJob's running jobs, by ID
	jobWG     sync.WaitGroup
	features  map[string]featureState // the plugin's features, by ID
}

// New returns the plugin with the ID and version its manifest states.
func New(id, version string) *Plugin {
	p := &Plugin{Core: &Core{}, id: id, version: version, srv: rpc.NewServer(nil), handlers: map[string]func(json.RawMessage){}, jobs: map[string]context.CancelFunc{}}
	p.srv.Handle(protocol.HealthMethod, func() {})
	p.srv.Handle(protocol.StopMethod, func(ctx context.Context) {
		// The core waits for the reply, so the plugin ends after it is sent.
		rpc.AfterReply(ctx, func() { p.stop() })
	})
	return p
}

// Register serves svc's exported methods as "<id>.<Method>", the names the
// manifest lists. A method's arguments may start with a context and are the
// call's positional arguments; its results are nothing, a value, an error, or
// a value and an error.
func (p *Plugin) Register(svc any) { p.srv.Register(p.id, svc) }

// Handle serves fn as the method or MCP tool named name, such as
// "hello.greet". A tool's one argument is its input object. fn has the shape
// Register's methods have.
func (p *Plugin) Handle(name string, fn any) { p.srv.Handle(name, fn) }

// ID is the plugin identifier used in the handshake and RPC namespace.
func (p *Plugin) ID() string { return p.id }

// DataDir is the plugin's own folder for files that must outlive an update.
func (p *Plugin) DataDir() string { return os.Getenv(protocol.DataDirEnv) }

// AppDir is the app's own folder, which holds the data folder of every plugin
// (protocol.md, "Starting"). A plugin uses it for files it shares with the core
// or with another plugin, such as the agents' managed homes.
func (p *Plugin) AppDir() string { return protocol.AppDir(p.DataDir()) }

// Settings decodes the plugin's current settings, as the core last sent them
// with defaults filled in, into v.
func (p *Plugin) Settings(v any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return json.Unmarshal(p.settings, v)
}

// OnEvent calls fn with the data of each core event with the given name, such
// as "jobs.cancel", one at a time and in order.
func (p *Plugin) OnEvent(name string, fn func(data json.RawMessage)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[name] = fn
}

// OnBroadcast subscribes to a named core broadcast (events capability).
// Register before Run. The core replaces the whole subscription at once,
// so Run sends the combined names before any OnConnect initial reads.
func (p *Plugin) OnBroadcast(name string, fn func(json.RawMessage)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[name] = fn
	if !slices.Contains(p.watched, name) {
		p.watched = append(p.watched, name)
	}
}

// OnConnect calls fn in Run once the plugin can call the core and before it
// tells the core it is ready, for setup that needs the core API. ctx ends
// when the plugin stops. If fn fails, Run returns its error.
func (p *Plugin) OnConnect(fn func(ctx context.Context) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onConnect = append(p.onConnect, fn)
}

// WatchEvents calls fn with each event the core sends the apps, one at a time
// and in order, from when the plugin connects (needs the forwardCalls
// capability).
func (p *Plugin) WatchEvents(fn func(name string, data json.RawMessage)) {
	p.OnEvent(protocol.ForwardEvent, func(data json.RawMessage) {
		var e struct {
			Name string          `json:"name"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			slog.Warn("An event from the core could not be read", "err", err)
			return
		}
		fn(e.Name, e.Data)
	})
	p.OnConnect(func(ctx context.Context) error { return p.Core.Call(ctx, "forward.watch", nil, true) })
}

// Emit sends the apps an event named "<id>.<name>".
func (p *Plugin) Emit(name string, data any) error {
	return p.sendEvent(p.id+"."+name, data)
}

// SetWarning shows a non-fatal problem in plugin settings until cleared with
// an empty string or the process stops. Like other status messages it is
// visible to clients, so never include secrets or raw diagnostics.
func (p *Plugin) SetWarning(message string) error {
	return p.sendEvent(protocol.WarningEvent, message)
}

func (p *Plugin) sendEvent(name string, data any) error {
	peer := p.Core.peer.Load()
	if peer == nil {
		return errNotConnected
	}
	return peer.Send(name, data)
}

// Run connects to the core, tells it the plugin is ready, and serves calls
// until the core stops the plugin (nil), ctx ends (nil), or the stream is lost
// (an error). Log with log/slog: Run makes it write JSON lines to stdout, which
// the core logs with their level.
func (p *Plugin) Run(ctx context.Context) error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	conn, err := p.connect()
	if err != nil {
		return err
	}
	return p.serve(ctx, conn)
}

func (p *Plugin) serve(ctx context.Context, conn io.ReadWriteCloser) error {
	ctx, p.stop = context.WithCancel(ctx)
	peer := rpc.NewPeer(ctx, conn, p.srv, p.onEvent)
	p.Core.peer.Store(peer)
	defer func() {
		p.stop()
		p.Core.peer.Store(nil)
		peer.Close()
		p.stopJobs()
	}()
	p.mu.Lock()
	setup := slices.Clone(p.onConnect)
	watched := slices.Clone(p.watched)
	p.mu.Unlock()
	if len(watched) > 0 {
		if err := p.Core.WatchEvents(ctx, watched...); err != nil {
			return err
		}
	}
	for _, fn := range setup {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	if err := peer.SendReady(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case <-peer.Done():
		return peer.Err()
	}
}

// connect dials the core's socket and runs the handshake, which is the one
// exchange whose params are an object rather than an array, so it is made
// before the connection becomes a rpc.Peer.
func (p *Plugin) connect() (io.ReadWriteCloser, error) {
	token, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("no launch token on stdin: %w", err)
	}
	sock := os.Getenv(protocol.SocketEnv)
	if sock == "" {
		return nil, fmt.Errorf("%s is not set: the core starts plugins", protocol.SocketEnv)
	}
	conn, err := net.Dial("unix", sock) // #nosec G704 -- The core names the socket in the plugin's environment.
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	reply, err := p.handshake(conn, reader, strings.TrimSpace(token))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	p.settings = reply.Settings
	// The reader may hold what the core sent after the reply.
	return struct {
		io.Reader
		io.WriteCloser
	}{reader, conn}, nil
}

type handshakeReply struct {
	Settings json.RawMessage `json:"settings"`
}

func (p *Plugin) handshake(w io.Writer, r *bufio.Reader, token string) (handshakeReply, error) {
	req := protocol.Handshake{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  protocol.HandshakeMethod,
		Params: protocol.HandshakeParams{
			Token: token, ID: p.id, Version: p.version, Protocol: protocol.Version,
		},
	}
	if err := json.NewEncoder(w).Encode(req); err != nil {
		return handshakeReply{}, err
	}
	line, err := r.ReadBytes('\n')
	if err != nil {
		return handshakeReply{}, fmt.Errorf("the core closed the connection at the handshake: %w", err)
	}
	var msg struct {
		Result handshakeReply `json:"result"`
		Error  *rpc.Error     `json:"error"`
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return handshakeReply{}, err
	}
	if msg.Error != nil {
		return handshakeReply{}, msg.Error
	}
	return msg.Result, nil
}

func (p *Plugin) onEvent(name string, data json.RawMessage) {
	p.mu.Lock()
	switch name {
	case protocol.SettingsChangedEvent:
		p.settings = data
	case featuresEvent:
		p.setFeatures(data)
	case protocol.CancelJobEvent:
		var e protocol.JobRef
		if json.Unmarshal(data, &e) == nil && p.jobs[e.ID] != nil {
			p.jobs[e.ID]()
		}
	}
	fn := p.handlers[name]
	p.mu.Unlock()
	if fn != nil {
		fn(data)
	}
}
