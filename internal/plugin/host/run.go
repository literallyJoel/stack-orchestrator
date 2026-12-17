package host

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// incompatibleError is a plugin refused at the handshake, which is not
// restarted.
type incompatibleError struct{ err error }

func (e *incompatibleError) Error() string { return e.err.Error() }

// run starts the plugin once, and returns when it stops: with ctx's error once
// asked to stop, or with why it crashed or was refused. It calls ready when the
// plugin is running.
func (s *Supervisor) run(ctx context.Context, log *slog.Logger, m *manifest.Manifest, dir string, ready func()) error {
	started := time.Now()
	sock := filepath.Join(s.runDir(), m.ID+".sock")
	_ = os.Remove(sock) // left behind by a server that did not stop cleanly
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	if err := os.Chmod(sock, 0o600); err != nil {
		return err
	}

	data := protocol.DataDir(s.appDir, m.ID)
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	var updates settingsStream
	stopWatching := s.settings.Watch(m.ID, updates.changed)
	defer stopWatching()
	values, err := s.settings.Get(m.ID)
	if err != nil {
		return fmt.Errorf("the plugin's settings could not be read: %w", err)
	}
	token := newToken()
	p, err := startProcess(log, s.part.of(m).Command, dir, sock, data, token, s.timing.stop)
	if err != nil {
		return err
	}
	var peer *rpc.Peer
	defer func() {
		if peer != nil && ctx.Err() != nil {
			p.askToStop(peer, s.timing.stop)
		}
		p.kill()
		if peer != nil {
			peer.Close()
		}
	}()

	conn, err := s.accept(ctx, l, p, m, token, values)
	if err != nil {
		return err
	}
	// Handle warnings in the lifecycle loop so they cannot arrive before
	// Running or overwrite the state of a replacement process.
	warnings := make(chan string, 1)
	done := make(chan struct{})
	defer close(done)
	onEvent := func(name string, data json.RawMessage) {
		if name != protocol.WarningEvent {
			s.forwardEvent(m.ID, name, data)
			return
		}
		var message string
		if json.Unmarshal(data, &message) == nil {
			select {
			case warnings <- message:
			case <-done:
			}
		}
	}
	// Not ctx: the plugin may still call the core while it stops.
	peer = rpc.NewPeer(identity.WithCaller(context.Background(), identity.Plugin(m.ID)), conn, s.api,
		onEvent)
	updates.attach(peer)

	notReady := time.NewTimer(time.Until(started.Add(s.timing.ready)))
	defer notReady.Stop()
	select {
	case <-peer.Ready():
	case <-notReady.C:
		return fmt.Errorf("the plugin was not ready within %v", s.timing.ready)
	case <-peer.Done():
		return p.lost(s.timing.stop)
	case <-ctx.Done():
		return ctx.Err()
	}
	s.setLive(m.ID, &live{m: m, peer: peer})
	defer s.setLive(m.ID, nil)
	ready()

	health := time.NewTicker(s.timing.healthEvery)
	defer health.Stop()
	for {
		select {
		case message := <-warnings:
			s.publishStatus(Status{Plugin: m.ID, State: Running, Message: message})
		case <-health.C:
			hctx, cancel := context.WithTimeout(ctx, s.timing.healthTimeout)
			err := peer.Call(hctx, protocol.HealthMethod, nil)
			cancel()
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case peer.Err() != nil:
				return p.lost(s.timing.stop)
			case err != nil:
				return fmt.Errorf("the plugin failed its health check: %w", err)
			}
		case <-peer.Done():
			return p.lost(s.timing.stop)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// settingsStream subscribes before the initial read so a save during startup
// cannot leave a plugin stuck with the handshake's settings. Each update is
// a complete snapshot, so only the last one needs to wait for authentication.
type settingsStream struct {
	mu      sync.Mutex
	peer    *rpc.Peer
	pending map[string]any
}

func (s *settingsStream) changed(values map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peer == nil {
		s.pending = values
		return
	}
	_ = s.peer.Send(protocol.SettingsChangedEvent, settings.Reveal(values))
}

func (s *settingsStream) attach(peer *rpc.Peer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peer = peer
	if s.pending != nil {
		_ = peer.Send(protocol.SettingsChangedEvent, settings.Reveal(s.pending))
		s.pending = nil
	}
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// accept waits for the plugin's one connection and runs its handshake. Both
// end early when the process exits or ctx ends.
func (s *Supervisor) accept(ctx context.Context, l *net.UnixListener, p *process, m *manifest.Manifest, token string, values map[string]any) (net.Conn, error) {
	defer context.AfterFunc(ctx, p.kill)()
	go func() {
		<-p.exited
		_ = l.Close()
	}()
	deadline := time.Now().Add(s.timing.handshake)
	_ = l.SetDeadline(deadline)
	conn, err := l.AcceptUnix()
	_ = l.Close() // one connection only
	switch {
	case ctx.Err() != nil:
		if conn != nil {
			_ = conn.Close()
		}
		return nil, ctx.Err()
	case err == nil:
		have := s.part.provides()
		result := handshakeResult{Protocol: have.Protocol, CoreAPI: have.CoreAPI, DesktopAPI: have.DesktopAPI, Settings: settings.Reveal(values)}
		return handshake(conn, m, token, result, p.cmd.Process.Pid, deadline)
	}
	select {
	case <-p.exited:
		return nil, p.exitErr()
	default:
		return nil, fmt.Errorf("the plugin did not connect: %w", err)
	}
}

// handshakeResult is what the core provides: the server offers the core API
// and the desktop app the desktop API, each leaving out the other.
type handshakeResult struct {
	Protocol   string         `json:"protocol"`
	CoreAPI    string         `json:"coreApi,omitempty"`
	DesktopAPI string         `json:"desktopApi,omitempty"`
	Settings   map[string]any `json:"settings"`
}

// handshake checks the plugin's handshake on conn (protocol.md, "Starting"),
// closing a connection without the launch token from the plugin's process
// without a reply, and replies with result. The connection it returns is ready
// for a Peer.
func handshake(conn *net.UnixConn, m *manifest.Manifest, token string, result handshakeResult, pid int, deadline time.Time) (net.Conn, error) {
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	if err := checkPeer(conn, pid); err != nil {
		return nil, err
	}
	_ = conn.SetReadDeadline(deadline)
	dec := json.NewDecoder(conn)
	var req protocol.Handshake
	if err := dec.Decode(&req); err != nil {
		return nil, fmt.Errorf("the plugin sent no handshake: %w", err)
	}
	if req.Method != protocol.HandshakeMethod || subtle.ConstantTimeCompare([]byte(req.Params.Token), []byte(token)) != 1 {
		return nil, errors.New("the connection did not send the launch token")
	}
	_ = conn.SetReadDeadline(time.Time{})

	if err := checkHandshake(m, req.Params.ID, req.Params.Version, req.Params.Protocol); err != nil {
		_ = reply(conn, req.ID, nil, &rpc.Error{Code: rpc.CodeIncompatible, Message: err.Error()})
		return nil, &incompatibleError{err}
	}
	if err := reply(conn, req.ID, result, nil); err != nil {
		return nil, err
	}
	ok = true
	// The decoder may have read past the handshake.
	return joinedConn{Reader: io.MultiReader(dec.Buffered(), conn), Conn: conn}, nil
}

// checkHandshake checks that the plugin is the one its manifest describes, and
// speaks a protocol the core supports.
func checkHandshake(m *manifest.Manifest, id, version, protocol string) error {
	if id != m.ID || version != m.Version {
		return fmt.Errorf("the plugin says it is %s %s, but its manifest is for %s %s", id, version, m.ID, m.Version)
	}
	// A plugin built against an older minor release of the protocol still works.
	supported, err := semver.NewConstraint("^" + protocol)
	if err != nil || !supported.Check(semver.MustParse(provides.Protocol)) {
		return fmt.Errorf("the plugin speaks protocol %q, and the core speaks %s", protocol, provides.Protocol)
	}
	return nil
}

func reply(w io.Writer, id json.RawMessage, result any, rpcErr *rpc.Error) error {
	return json.NewEncoder(w).Encode(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result,omitempty"`
		Error   *rpc.Error      `json:"error,omitempty"`
	}{"2.0", id, result, rpcErr})
}

// joinedConn reads what a decoder buffered before the rest of the connection.
type joinedConn struct {
	io.Reader
	net.Conn
}

func (c joinedConn) Read(b []byte) (int, error) { return c.Reader.Read(b) }

// checkPeer checks that conn comes from the process with the given PID.
func checkPeer(conn *net.UnixConn, pid int) error {
	got, err := peerPID(conn)
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		return nil // Windows: the launch token alone identifies the plugin
	case err != nil:
		return err
	case got != pid:
		return fmt.Errorf("the connection came from process %d, not the plugin's %d", got, pid)
	}
	return nil
}

// process is a started plugin process.
type process struct {
	cmd    *exec.Cmd
	exited chan struct{}
	err    error // how it exited, once exited is closed
}

// startProcess starts the plugin's command in dir, with its socket and data
// folder in the environment and the launch token on stdin, logging its output.
func startProcess(log *slog.Logger, command []string, dir, sock, data, token string, waitDelay time.Duration) (*process, error) {
	name := filepath.Join(dir, filepath.FromSlash(command[0]))
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name += ".exe"
	}
	cmd := exec.Command(name, command[1:]...) // #nosec G204 -- Runs the command of a plugin the user enabled.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), protocol.SocketEnv+"="+sock, protocol.DataDirEnv+"="+data)
	cmd.Stdin = strings.NewReader(token + "\n")
	var logged sync.WaitGroup
	stdout, stderr := logLines(&logged, log, slog.LevelInfo), logLines(&logged, log, slog.LevelWarn)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Output held open by the plugin's own children does not keep it running.
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		_, _ = stdout.Close(), stderr.Close()
		return nil, err
	}
	p := &process{cmd: cmd, exited: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		_, _ = stdout.Close(), stderr.Close()
		logged.Wait() // so its last words come before its new state
		close(p.exited)
	}()
	return p, nil
}

func (p *process) exitErr() error {
	if p.err == nil {
		return errors.New("the plugin exited")
	}
	return fmt.Errorf("the plugin exited: %w", p.err)
}

// lost says why the plugin's stream ended. A plugin must exit when it does,
// so it waits up to limit to report how.
func (p *process) lost(limit time.Duration) error {
	select {
	case <-p.exited:
		return p.exitErr()
	case <-time.After(limit):
		return errors.New("the plugin closed its connection")
	}
}

// askToStop sends $/stop, and waits up to limit for the process to exit.
func (p *process) askToStop(peer *rpc.Peer, limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	go func() { _ = peer.Call(ctx, protocol.StopMethod, nil) }()
	select {
	case <-p.exited:
	case <-ctx.Done():
	}
}

// kill ends the process if it is still running, and waits for it.
func (p *process) kill() {
	_ = p.cmd.Process.Kill()
	<-p.exited
}

// logLines logs each line written to it, at level unless the line is a JSON
// record from log/slog (protocol.md, "Logs").
func logLines(wg *sync.WaitGroup, log *slog.Logger, level slog.Level) io.WriteCloser {
	r, w := io.Pipe()
	wg.Go(func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			logLine(log, level, sc.Bytes())
		}
		_, _ = io.Copy(io.Discard, r) // past a line too long to scan, so the plugin never blocks
	})
	return w
}

func logLine(log *slog.Logger, level slog.Level, line []byte) {
	var rec map[string]any
	if json.Unmarshal(line, &rec) == nil {
		msg, hasMsg := rec["msg"].(string)
		name, hasLevel := rec["level"].(string)
		var recLevel slog.Level
		if hasMsg && hasLevel && recLevel.UnmarshalText([]byte(name)) == nil {
			delete(rec, "msg")
			delete(rec, "level")
			delete(rec, "time") // the server's log has its own
			args := make([]any, 0, 2*len(rec))
			for _, k := range slices.Sorted(maps.Keys(rec)) {
				args = append(args, k, rec[k])
			}
			log.Log(context.Background(), recLevel, msg, args...)
			return
		}
	}
	log.Log(context.Background(), level, string(line))
}
