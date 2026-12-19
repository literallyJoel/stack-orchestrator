package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// transport reaches the host of a saved server (docs/plugins/desktop-api.md,
// "Transports"): a plugin on this computer that contributes core.transport.
// Every call takes the saved server's settings, which only the transport
// reads. The server on this computer is reached without one: the app starts it
// itself.
type transport interface {
	// Connect starts a client of the server on the host. An interactive
	// connection may ask the user, such as for a passphrase.
	Connect(ctx context.Context, settings json.RawMessage, interactive bool, onEvent func(string, json.RawMessage)) (*rpc.Client, error)
	// Run runs a shell command line on the host, in a login shell, with stdin
	// as its input. A command that fails is a result; an error means the
	// host could not be reached.
	Run(ctx context.Context, settings json.RawMessage, command string, stdin []byte) (desktopapi.RunResult, error)
	// TerminalCommand returns the program and arguments that run a shell
	// command line on the host, from a terminal on this computer.
	TerminalCommand(ctx context.Context, settings json.RawMessage, command string) ([]string, error)
	// EditorAddress returns where the editor opens the host's folders, or ""
	// when it can't.
	EditorAddress(ctx context.Context, settings json.RawMessage, editor string) (string, error)
	// IsLocal reports whether the host is this computer, so its paths and
	// commands are this computer's.
	IsLocal(ctx context.Context, settings json.RawMessage) (bool, error)
	// Security says how the transport encrypts and authenticates connections.
	Security() manifest.Transport
}

// checkSecure refuses a transport to another computer that does not say how
// it encrypts and authenticates the connection.
func checkSecure(t Target, s manifest.Transport) error {
	if s.Encryption == "" || s.Authentication == "" {
		return fmt.Errorf("%s does not say how it encrypts and authenticates the connection to %s, so the app won't use it", t.Transport, t.label())
	}
	return nil
}

// pluginTransport is the transport a plugin's desktop part contributes, which
// the app calls through the supervisor as the owner of core.transport.
type pluginTransport struct {
	host     *host.Supervisor
	id       string
	security manifest.Transport
}

func (p pluginTransport) call(ctx context.Context, name string, result any, args ...any) error {
	raw, err := marshalArgs(args)
	if err != nil {
		return err
	}
	out, err := p.host.CallContributor(ctx, p.id, host.TransportPoint+"."+name, raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

func (p pluginTransport) Connect(ctx context.Context, settings json.RawMessage, interactive bool, onEvent func(string, json.RawMessage)) (*rpc.Client, error) {
	var c desktopapi.Connection
	if err := p.call(ctx, "Connect", &c, settings, interactive); err != nil {
		return nil, err
	}
	if len(c.Command) == 0 {
		return nil, fmt.Errorf("the %s plugin gave no command to connect with", p.id)
	}
	// The connection outlives the dial request. processConn owns the child.
	cmd := sysenv.Command(context.Background(), "", nil, c.Command[0], c.Command[1:]...)
	for name, value := range c.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return dialCommand(ctx, cmd, onEvent, func(msg string) string { return desktopapi.Explain(msg, c.Advice) })
}

func (p pluginTransport) Run(ctx context.Context, settings json.RawMessage, command string, stdin []byte) (desktopapi.RunResult, error) {
	var r desktopapi.RunResult
	err := p.call(ctx, "Run", &r, settings, command, stdin)
	return r, err
}

func (p pluginTransport) TerminalCommand(ctx context.Context, settings json.RawMessage, command string) ([]string, error) {
	var argv []string
	if err := p.call(ctx, "TerminalCommand", &argv, settings, command); err != nil {
		return nil, err
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("the %s plugin gave no terminal command", p.id)
	}
	return argv, nil
}

func (p pluginTransport) EditorAddress(ctx context.Context, settings json.RawMessage, editor string) (string, error) {
	var address *string
	if err := p.call(ctx, "EditorAddress", &address, settings, editor); err != nil || address == nil {
		return "", err
	}
	return *address, nil
}

func (p pluginTransport) IsLocal(ctx context.Context, settings json.RawMessage) (bool, error) {
	var local bool
	err := p.call(ctx, "IsLocal", &local, settings)
	return local, err
}

func (p pluginTransport) Security() manifest.Transport { return p.security }

// dialCommand runs cmd on this computer and speaks the protocol to the server
// over its stdin and stdout. When no server answers, the error is what cmd
// printed, passed through explain.
func dialCommand(ctx context.Context, cmd *exec.Cmd, onEvent func(string, json.RawMessage), explain func(string) string) (*rpc.Client, error) {
	// A transport can start SSH as a child. Closing stdin alone won't stop
	// it while it waits for approval, so the connection owns a process group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &tailBuffer{max: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", filepath.Base(cmd.Path), err)
	}
	rw := &processConn{cmd: cmd, stdin: stdin, stdout: stdout, done: make(chan struct{})}
	client, err := rpc.NewClient(ctx, rw, onEvent)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("the connection ended: %w", ctx.Err())
		}
		// Wait for os/exec to finish copying stderr before reporting the failure.
		select {
		case <-rw.done:
		case <-ctx.Done():
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(explain(msg))
		}
		return nil, err
	}
	return client, nil
}

// processConn is a child process's stdin and stdout as one stream.
type processConn struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	done   chan struct{}
	once   sync.Once
}

func (p *processConn) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *processConn) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *processConn) Close() error {
	p.once.Do(func() {
		_ = p.stdin.Close()
		_ = p.stdout.Close()
		if p.cmd.Process != nil {
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		}
		go func() {
			defer close(p.done)
			_ = p.cmd.Wait()
		}()
	})
	return nil
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if extra := t.buf.Len() - t.max; extra > 0 {
		t.buf.Next(extra)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
