package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// maxSocketPath is the longest Unix socket path every supported system takes.
const maxSocketPath = 103

// maxLog is the size at which the background server's log is rotated.
const maxLog = 5 << 20

// ErrRunning means another server already serves the app folder.
var ErrRunning = errors.New("a Stack Orchestrator server is already running for this folder")

// DefaultAppDir is the app's config folder: ~/Library/Application Support on
// macOS, and $XDG_CONFIG_HOME or ~/.config on Linux. STACK_ORCHESTRATOR_DIR
// overrides it.
func DefaultAppDir() (string, error) {
	if dir := os.Getenv("STACK_ORCHESTRATOR_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "StackOrchestrator"), nil
}

// SocketPath is where the server for appDir listens. Only the user can open it.
func SocketPath(appDir string) string { return filepath.Join(appDir, "server.sock") }

func logPath(appDir string) string { return filepath.Join(appDir, "server.log") }

// Serve runs the server for appDir in the foreground until it is stopped by a
// signal or a client. program is the standalone server's executable, or "" for
// the app's own server (see Server.program). When ServerService.Update
// restarts the server itself, Serve then runs the new build in its place, with
// the same arguments.
func Serve(appDir, program string) error {
	reexec, err := serve(appDir, program)
	if err != nil || !reexec {
		return err
	}
	log.Printf("Restarting on the new build")
	return syscall.Exec(program, os.Args, os.Environ()) // #nosec G204 G702 -- program is this server's own executable, which Update replaced.
}

// serve runs the server until it stops, and says whether to run the new build
// Update installed in its place.
func serve(appDir, program string) (reexec bool, err error) {
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		return false, err
	}
	lock, err := lockDaemon(appDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = lock.Close() }()

	sock := SocketPath(appDir)
	if len(sock) > maxSocketPath {
		return false, fmt.Errorf("the socket path %s is too long for the system. Set STACK_ORCHESTRATOR_DIR to a shorter folder", sock)
	}
	// Holding the lock means no server is using a socket left behind.
	_ = os.Remove(sock)
	old := syscall.Umask(0o077)
	l, err := net.Listen("unix", sock)
	syscall.Umask(old)
	if err != nil {
		return false, fmt.Errorf("listen on %s: %w", sock, err)
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		_ = l.Close()
		return false, err
	}

	stopped := make(chan struct{})
	stop := sync.OnceFunc(func() {
		close(stopped)
		_ = l.Close()
	})
	srv := New(appDir, stop)
	srv.program = program
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case sig := <-signals:
			log.Printf("Stopping on %v", sig)
			stop()
		case <-stopped:
		}
	}()

	log.Printf("Stack Orchestrator server %s listening on %s", Version(), sock)
	srv.Start()
	defer srv.Stop()
	err = srv.RPC.Serve(l)
	return srv.reexec.Load(), err
}

// Dial connects to the server for appDir.
func Dial(appDir string) (net.Conn, error) {
	return net.DialTimeout("unix", SocketPath(appDir), 5*time.Second)
}

func lockDaemon(appDir string) (*os.File, error) {
	root, err := os.OpenRoot(appDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	lock, err := root.OpenFile("server.lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, fmt.Errorf("lock %s: %w", lock.Name(), err)
	}
	return lock, nil
}

// WaitStopped waits until another daemon can acquire this app folder.
func WaitStopped(ctx context.Context, appDir string) error {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		lock, err := lockDaemon(appDir)
		if err == nil {
			return lock.Close()
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if !errors.Is(err, ErrRunning) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the old server did not stop: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// EnsureRunning connects to the server for appDir, first starting one in the
// background with exe and args if none is running. The server outlives the
// process that started it.
func EnsureRunning(ctx context.Context, appDir, exe string, args ...string) (net.Conn, error) {
	if conn, err := Dial(appDir); err == nil {
		return conn, nil
	}
	if err := spawn(appDir, exe, args...); err != nil {
		return nil, err
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		conn, err := Dial(appDir)
		if err == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			msg := "the server did not start"
			if tail := logTail(appDir); tail != "" {
				msg += ". Its log ends: " + tail
			}
			return nil, errors.New(msg)
		case <-tick.C:
		}
	}
}

func spawn(appDir, exe string, args ...string) error {
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(appDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	path := filepath.Base(logPath(appDir))
	if info, err := root.Lstat(path); err == nil && info.Size() > maxLog {
		_ = root.Rename(path, path+".1")
	}
	out, err := root.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	cmd := exec.Command(exe, args...) // #nosec G204 -- The client launches its own executable in serve mode; RPC clients do not choose the executable.
	cmd.Dir, _ = os.UserHomeDir()
	cmd.Stdout = out
	cmd.Stderr = out
	// Its own session, so it is not stopped with the terminal, SSH session or
	// app that started it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), "STACK_ORCHESTRATOR_DIR="+appDir)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the server: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func logTail(appDir string) string {
	b, err := os.ReadFile(logPath(appDir))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, " / ")
}

// Bridge copies between the server's socket and stdin and stdout, for a client
// that reaches this machine over SSH.
func Bridge(conn net.Conn, stdin io.Reader, stdout io.Writer) error {
	go func() {
		_, _ = io.Copy(conn, stdin)
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
	}()
	_, err := io.Copy(stdout, conn)
	return errors.Join(err, conn.Close())
}

// Main runs the server's command line. It is shared by the server binary and
// the app, which runs its own local server with "serve".
func Main(name string, args []string) int {
	log.SetFlags(log.LstdFlags)
	usage := func() {
		fmt.Fprintf(os.Stderr, `Usage: %s <command>

Commands:
  serve              Run the server in the foreground.
  dial               Connect stdin and stdout to the server, starting it in the
                     background if needed. The app runs this over SSH.
  status             Show whether the server is running.
  stop [--force]     Stop the server. --force stops it even while jobs run.
  install-service    Run the server at login, with systemd or launchd.
  uninstall-service  Stop running the server at login.
  version            Print the version.
  update [--check] [--version X.Y.Z]
                     Install the latest release, or X.Y.Z, in place of this
                     program and restart the server. --check only says if one
                     is available. Run update --help for the steps the app runs.
  contract           Print the fingerprint of the API the app uses, which an
                     update checks against the app.
  methods            List the server's methods, with their arguments and results.
  call [--no-wait] <Service.Method> [arguments...]
                     Call a method and print its result as JSON. String
                     arguments are given as is, others as JSON, and - reads one
                     from standard input. A method that starts a job is
                     followed until the job ends. Run call --help for more.
  plugins list | enable <id> | disable <id> | install <file> | logs <id>
                     Manage the server's plugins.
  restricted <pattern>...
                     For an SSH key's forced command: run the client's
                     methods, call or plugins command when the method matches
                     a pattern, such as StackService.* or JobService.Output.

The server keeps its settings in %s.
Set STACK_ORCHESTRATOR_DIR to use another folder.
`, name, defaultDirForHelp())
	}
	if len(args) == 0 {
		usage()
		return 2
	}
	force := args[0] == "stop" && len(args) == 2 && args[1] == "--force"
	switch args[0] {
	case "serve", "dial", "status", "stop", "install-service", "uninstall-service", "version", "contract", "methods":
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			usage()
			return 0
		}
		if len(args) > 1 && !force {
			fmt.Fprintf(os.Stderr, "%s %s: unexpected arguments %q\n", name, args[0], args[1:])
			return 2
		}
	}
	appDir, err := DefaultAppDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	switch args[0] {
	case "serve":
		program := ""
		if name == Program {
			if program, err = programPath(); err != nil {
				return fail(err)
			}
		}
		if err := Serve(appDir, program); err != nil {
			if errors.Is(err, ErrRunning) {
				fmt.Fprintln(os.Stderr, err)
				return 0
			}
			return fail(err)
		}
		return 0
	case "dial":
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		conn, err := EnsureRunning(ctx, appDir, exe, "serve")
		cancel()
		if err != nil {
			return fail(err)
		}
		if err := Bridge(conn, os.Stdin, os.Stdout); err != nil {
			return fail(err)
		}
		return 0
	case "status":
		var info ServerInfo
		err := callLocal(appDir, "ServerService.Info", &info)
		if err != nil {
			fmt.Printf("Not running (%v)\n", err)
			return 3
		}
		fmt.Printf("Running: version %s, %d clients, %d running jobs, since %s\nSettings: %s\n",
			info.Version, info.Clients, info.RunningJobs, info.StartedAt.Format(time.RFC1123), info.AppDir)
		return 0
	case "stop":
		if err := callLocal(appDir, "ServerService.Stop", nil, force); err != nil {
			return fail(err)
		}
		fmt.Println("Stopped")
		return 0
	case "install-service":
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		msg, err := installService(exe, appDir)
		if err != nil {
			return fail(err)
		}
		fmt.Println(msg)
		return 0
	case "uninstall-service":
		msg, err := uninstallService()
		if err != nil {
			return fail(err)
		}
		fmt.Println(msg)
		return 0
	case "version":
		fmt.Println(Version())
		return 0
	case "update":
		if name != Program {
			return fail(errors.New("update is for the standalone server. The app is not updated here"))
		}
		exe, err := programPath()
		if err != nil {
			return fail(err)
		}
		return newUpdater(appDir, exe).run(args[1:])
	case "contract":
		fmt.Println(New("", nil).Contract())
		return 0
	case "methods":
		return newCLI(appDir, "", nil).methods()
	case "call":
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		return newCLI(appDir, exe, nil).call(args[1:])
	case "plugins":
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		return newCLI(appDir, exe, nil).plugins(args[1:])
	case "restricted":
		exe, err := os.Executable()
		if err != nil {
			return fail(err)
		}
		if len(args) < 2 {
			return fail(errors.New("restricted needs at least one method pattern"))
		}
		return newCLI(appDir, exe, args[1:]).restricted(os.Getenv("SSH_ORIGINAL_COMMAND"))
	case "help", "-h", "--help":
		usage()
		return 0
	default:
		usage()
		return 2
	}
}

// programPath is this program's executable, the file an update replaces
// rather than a link to it.
func programPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe, nil
}

func defaultDirForHelp() string {
	dir, err := DefaultAppDir()
	if err != nil {
		return "the app's config folder"
	}
	return dir
}

func localClient(ctx context.Context, appDir string) (*rpc.Client, error) {
	conn, err := Dial(appDir)
	if err != nil {
		return nil, fmt.Errorf("no server is running: %w", err)
	}
	return rpc.NewClient(ctx, conn, nil)
}

func callLocal(appDir, method string, result any, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := localClient(ctx, appDir)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(ctx, method, result, args...)
}
