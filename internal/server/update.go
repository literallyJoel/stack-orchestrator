package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/serverinstall/protocol"
)

// Program is the name of the standalone server, which is the only program
// that updates itself: the app updates its own build another way.
const Program = "stack-orchestrator-server"

const updateTimeout = 10 * time.Minute

var (
	errJobsRunning = errors.New("jobs are running on the server. Wait for them to finish, then update it")
	errDevelopment = errors.New("this is a development build, which is not updated from releases. Build the server again from its checkout")
)

const updateUsage = `Usage: ` + Program + ` update [--check] [--version X.Y.Z]
       ` + Program + ` update download [--version X.Y.Z]
       ` + Program + ` update install <file>

update installs the latest release, or X.Y.Z, in place of this program, then
restarts the server: its systemd or launchd service, or else a server started
by hand is stopped, and the next connection starts the new build. It refuses
while jobs are running, and for a development build.

--check only says which version runs and which is the latest. It exits 0
whether or not an update is available.

The app runs the steps of update one at a time to show each. download saves
the release's server, checked against the release's SHA256SUMS, next to this
program and prints where; install checks that the file runs, replaces this
program with it and restarts the server.

Each step prints "name: value" lines, and other lines are for people:
  --check   running: <version>, latest: <version>, release: <page>, jobs: <count>
  download  version: <version>, staged: <file>
  install   installed: <version>, restart: <what was restarted>
Exit status: 0 done, 1 failed (see standard error), 2 wrong arguments, 4 jobs are running.
`

type updater struct {
	exe     string
	client  release.Client
	stdout  io.Writer
	stderr  io.Writer
	jobs    func() (int, error)
	restart func() (string, error)
}

func newUpdater(appDir, exe string) *updater {
	u := &updater{exe: exe, client: release.GitHub, stdout: os.Stdout, stderr: os.Stderr}
	u.jobs = func() (int, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		client, err := localClient(ctx, appDir)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		defer client.Close()
		if running := client.Hello().Executable; running != exe {
			return 0, fmt.Errorf("the server in %s runs %s, so updating %s would restart a different server", appDir, running, exe)
		}
		var info ServerInfo
		err = client.Call(ctx, "ServerService.Info", &info)
		return info.RunningJobs, err
	}
	u.restart = func() (string, error) { return restartServer(appDir) }
	return u
}

func (u *updater) run(args []string) int {
	step := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		step, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(u.stderr)
	flags.Usage = func() { _, _ = fmt.Fprint(u.stderr, updateUsage) }
	check := flags.Bool("check", false, "")
	version := flags.String("version", "", "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	var err error
	switch {
	case step == "" && *check && *version == "" && flags.NArg() == 0:
		err = u.check(ctx)
	case step == "" && !*check && flags.NArg() == 0:
		err = u.report(u.update(ctx, *version))
	case step == "download" && !*check && flags.NArg() == 0:
		err = u.downloadStep(ctx, *version)
	case step == "install" && !*check && *version == "" && flags.NArg() == 1:
		err = u.report(u.install(flags.Arg(0)))
	default:
		flags.Usage()
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errJobsRunning):
		_, _ = fmt.Fprintln(u.stderr, err)
		return protocol.ExitJobsRunning
	}
	_, _ = fmt.Fprintf(u.stderr, "%s: %v\n", Program, err)
	return 1
}

func (u *updater) check(ctx context.Context) error {
	latest, err := u.client.Latest(ctx)
	if err != nil {
		return err
	}
	jobs, err := u.jobs()
	if err != nil {
		return err
	}
	protocol.UpdateCheck{Running: Version(), Jobs: jobs}.Write(u.stdout, latest.Tag, latest.URL)
	if ReleaseVersion() == "" {
		_, _ = fmt.Fprintln(u.stdout, errDevelopment)
		return nil
	}
	if newer, err := release.Newer(latest.Version, ReleaseVersion()); err != nil {
		return err
	} else if newer {
		_, _ = fmt.Fprintf(u.stdout, "%s is available. Run `%s update` to install it.\n", latest.Tag, Program)
	} else {
		_, _ = fmt.Fprintln(u.stdout, "The server is up to date.")
	}
	return nil
}

// report prints what an install did, or that the latest release already runs
// when it installed nothing.
func (u *updater) report(installed, restarted string, err error) error {
	switch {
	case err != nil:
	case installed == "":
		_, _ = fmt.Fprintf(u.stdout, "The server is up to date: %s.\n", Version())
	default:
		protocol.WriteInstall(u.stdout, installed, restarted)
	}
	return err
}

// update downloads a release, version or the latest, and installs it. It
// returns what install does, and installs nothing when the latest already runs.
func (u *updater) update(ctx context.Context, version string) (installed, restarted string, err error) {
	tag, err := u.tag(ctx, version)
	if err != nil {
		return "", "", err
	}
	if version == "" {
		if newer, err := release.Newer(tag, ReleaseVersion()); err != nil || !newer {
			return "", "", err
		}
	}
	staged, err := u.download(ctx, tag)
	if err != nil {
		return "", "", err
	}
	return u.install(staged)
}

func (u *updater) downloadStep(ctx context.Context, version string) error {
	tag, err := u.tag(ctx, version)
	if err != nil {
		return err
	}
	_, err = u.download(ctx, tag)
	return err
}

func (u *updater) tag(ctx context.Context, version string) (string, error) {
	if ReleaseVersion() == "" {
		return "", errDevelopment
	}
	if version == "" {
		latest, err := u.client.Latest(ctx)
		return latest.Tag, err
	}
	version = strings.TrimPrefix(version, "v")
	if _, err := semver.StrictNewVersion(version); err != nil {
		return "", fmt.Errorf("%q is not a version such as 1.4.0", version)
	}
	return release.Tag(version), nil
}

// download saves the release's server next to the program, so installing it
// is one rename, and returns where.
func (u *updater) download(ctx context.Context, tag string) (string, error) {
	staged, err := os.CreateTemp(filepath.Dir(u.exe), "."+filepath.Base(u.exe)+".update-*")
	if err != nil {
		return "", fmt.Errorf("cannot save the update next to %s: %w", u.exe, err)
	}
	if err := u.fetch(ctx, tag, staged); err != nil {
		_ = os.Remove(staged.Name())
		return "", err
	}
	protocol.WriteDownload(u.stdout, tag, staged.Name())
	return staged.Name(), nil
}

// fetch writes the server of the release tagged tag, for this platform, to
// staged and closes it.
func (u *updater) fetch(ctx context.Context, tag string, staged *os.File) (err error) {
	defer func() { err = errors.Join(err, staged.Close()) }()
	asset := Program + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	archive, err := u.client.Download(ctx, tag, asset, "")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(archive) }()
	if err := release.Extract(archive, Program, staged); err != nil {
		return fmt.Errorf("%s: %w", asset, err)
	}
	return staged.Chmod(0o755)
}

// install replaces the program with the staged file, once it runs, and
// restarts the server. It returns the version installed and how the server
// restarted. The staged file is used up either way.
func (u *updater) install(staged string) (version, restarted string, err error) {
	defer func() { _ = os.Remove(staged) }()
	if ReleaseVersion() == "" {
		return "", "", errDevelopment
	}
	if jobs, err := u.jobs(); err != nil {
		return "", "", err
	} else if jobs > 0 {
		return "", "", errJobsRunning
	}
	out, err := exec.Command(staged, "version").Output() // #nosec G204 -- The staged file is the server the user is installing.
	version = strings.TrimSpace(string(out))
	if err == nil && version == "" {
		err = errors.New("it printed no version")
	}
	if err != nil {
		return "", "", fmt.Errorf("the new server does not run, so it was not installed: %w", err)
	}
	// One rename, so a client connecting now gets either build whole.
	if err := os.Rename(staged, u.exe); err != nil {
		return "", "", fmt.Errorf("could not replace %s: %w", u.exe, err)
	}
	restarted, err = u.restart()
	if err != nil {
		return "", "", fmt.Errorf("installed %s, but could not restart the server: %w. Stop it with `%s stop`, then reconnect", version, err, Program)
	}
	return version, restarted, nil
}

// restartServer makes the installed build run and says how: it restarts the
// service that runs the server, or stops a server started by hand, so the next
// connection starts the new build.
func restartServer(appDir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if client, err := localClient(ctx, appDir); err == nil {
		pid := client.Hello().PID
		client.Close()
		if name, restart := runningService(pid); restart != nil {
			return name, restart.Run()
		}
	}
	return "stopped the server, if it was running", stopForService(appDir)
}

// The service name is per user. A detached server with a different app
// directory can run alongside it, so only restart the manager's own PID.
func runningService(pid int) (string, *exec.Cmd) {
	if pid <= 0 {
		return "", nil
	}
	want := strconv.Itoa(pid)
	switch runtime.GOOS {
	case "linux":
		out, err := exec.Command("systemctl", "--user", "show", "-p", "MainPID", "--value", systemdUnit).Output()
		if err == nil && strings.TrimSpace(string(out)) == want {
			return "systemd service", exec.Command("systemctl", "--user", "restart", systemdUnit)
		}
	case "darwin":
		target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + launchdLabel
		out, err := exec.Command("launchctl", "print", target).Output() // #nosec G204 -- The target is the current numeric UID and a fixed label.
		if err == nil {
			for line := range strings.Lines(string(out)) {
				if strings.TrimSpace(line) == "pid = "+want {
					return "launchd agent", exec.Command("launchctl", "kickstart", "-k", target) // #nosec G204 -- As above.
				}
			}
		}
	}
	return "", nil
}

// ServerUpdated is what ServerService.Update installed.
type ServerUpdated struct {
	Version string `json:"version"`
	// Restart says what restarts the server on it.
	Restart string `json:"restart"`
}

// Update installs the latest release in place of this server, as the update
// command does, and restarts the server on it once the caller has the answer.
// It is for browsers, which cannot run the command; only admins may call it.
func (s *ServerService) Update(ctx context.Context) (ServerUpdated, error) {
	if s.s.program == "" {
		return ServerUpdated{}, errors.New("this server is the app's own, which updates with the app. Update the app on the server's computer")
	}
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	u := newUpdater(s.s.Deps.AppDir, s.s.program)
	u.client, u.stdout = s.s.updates.client, io.Discard
	u.jobs = func() (int, error) { return s.runningJobs(), nil }
	u.restart = func() (string, error) {
		how, restart := s.s.restartOnUpdate()
		rpc.AfterReply(ctx, restart)
		return how, nil
	}
	version, restart, err := u.update(ctx, "")
	if err == nil && version == "" {
		err = fmt.Errorf("the server already runs the latest release, %s", Version())
	}
	return ServerUpdated{Version: version, Restart: restart}, err
}

// restartUpdated returns what restarts the server on the build Update
// installed, and the function that does it: the service manager that runs the
// server, or else the server itself, which stops and runs the new build in its
// place, as nothing else would start it again (a browser cannot run dial).
func (s *Server) restartUpdated() (string, func()) {
	if name, restart := runningService(os.Getpid()); restart != nil {
		return name, func() {
			if err := restart.Run(); err != nil {
				log.Printf("Could not restart the %s on the new build: %v", name, err)
			}
		}
	}
	return "the server itself", func() {
		s.reexec.Store(true)
		s.stop()
	}
}
