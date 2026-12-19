// Package serverinstall installs a stack-orchestrator-server on a host the app
// reaches through a transport: to update the server it runs, or, for the ssh
// plugin, to put one on a host that has none. A release server updates itself
// with its own update command, which the app runs one step at a time.
package serverinstall

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/serverinstall/protocol"
	"github.com/literallyJoel/stack-orchestrator/pkg/shell"
	"github.com/literallyJoel/stack-orchestrator/pkg/sysenv"
)

// Runner runs a shell command line on the host, feeding it stdin, as a
// transport's Run does.
type Runner func(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error)

//go:embed install-server.sh
var installScript string

var (
	// ErrContractMismatch is the script's refusal of a server whose API
	// differs from the app's.
	ErrContractMismatch = errors.New("the new server does not match the app")
	// ErrJobsRunning is the server update command's refusal while jobs run.
	ErrJobsRunning = errors.New("jobs are running on the server")
)

// refusal is a failure, with the host's own message, that errors.Is tells
// apart by its reason.
type refusal struct {
	error
	reason error
}

func (r refusal) Is(target error) bool { return target == r.reason }

// Install puts the server this app was made for (build) at executable on the
// host, a shell word: in place of the server the host runs, or, with
// newInstall, where the host has none yet. A release build downloads its
// release on the host; a development build builds the server from its
// checkout. A release server is updated with CheckUpdate, DownloadUpdate and
// InstallUpdate instead.
func Install(ctx context.Context, run Runner, executable string, build desktopapi.ServerBuild, newInstall bool) error {
	h := host{run: run, newInstall: newInstall}
	if build.Release != "" {
		_, err := h.script(ctx, nil, "download", executable, build.Contract, release.GitHub.DownloadURL(release.Tag(build.Release)))
		return err
	}
	if build.Source == "" {
		return errors.New("this app is a development build without its checkout, so it cannot make a server to install")
	}
	goos, goarch, err := h.platform(ctx, executable)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "stack-orchestrator-server-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	bin := filepath.Join(dir, "stack-orchestrator-server")
	if err := BuildServer(ctx, build.Source, goos, goarch, bin); err != nil {
		return err
	}
	program, err := os.ReadFile(bin) // #nosec G304 -- Reads the server just built into a private temporary folder.
	if err != nil {
		return err
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	if _, err := w.Write(program); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_, err = h.script(ctx, gz.Bytes(), "upload", executable, build.Contract)
	if errors.Is(err, ErrContractMismatch) {
		return fmt.Errorf("the server built from %s does not match this app, because the checkout has changed since the app was built. Rebuild the app from it, then install the server", build.Source)
	}
	return err
}

// Platform checks that a server can be installed at executable on the host
// and returns the host's GOOS and GOARCH.
func Platform(ctx context.Context, run Runner, executable string, newInstall bool) (string, string, error) {
	return host{run: run, newInstall: newInstall}.platform(ctx, executable)
}

type host struct {
	run        Runner
	newInstall bool
}

// script runs install-server.sh with args on the host and returns what it
// printed.
func (h host) script(ctx context.Context, stdin []byte, args ...string) (string, error) {
	command := "sh -c " + shell.Quote(installScript) + " install-server " + shell.Join(args)
	if h.newInstall {
		command = "NEW_INSTALL=1 " + command
	}
	return h.exec(ctx, command, stdin)
}

// install-server.sh exits with 3 for a server with an incompatible API.
func (h host) exec(ctx context.Context, command string, stdin []byte) (string, error) {
	r, err := h.run(ctx, command, stdin)
	if err != nil {
		return "", err
	}
	if r.ExitCode == 0 {
		return r.Stdout, nil
	}
	err = errors.New(cmp.Or(strings.TrimSpace(r.Stderr), fmt.Sprintf("the command on the host stopped with status %d", r.ExitCode)))
	switch r.ExitCode {
	case 3:
		return "", refusal{err, ErrContractMismatch}
	case protocol.ExitJobsRunning:
		return "", refusal{err, ErrJobsRunning}
	}
	return "", err
}

func (h host) platform(ctx context.Context, executable string) (string, string, error) {
	out, err := h.script(ctx, nil, "platform", executable)
	if err != nil {
		return "", "", err
	}
	if goos, goarch, ok := strings.Cut(protocol.Fields(out)["platform"], " "); ok {
		return goos, goarch, nil
	}
	return "", "", errors.New("it did not report its platform")
}

type UpdateCheck = protocol.UpdateCheck

// CheckUpdate asks the server at executable on the host, a shell word, which
// version it runs and how many jobs are running.
func CheckUpdate(ctx context.Context, run Runner, executable string) (UpdateCheck, error) {
	out, err := host{run: run}.exec(ctx, executable+" update --check", nil)
	if err != nil {
		return UpdateCheck{}, err
	}
	return protocol.ReadCheck(out)
}

// DownloadUpdate has the server download and verify its release version on
// the host, and returns where it staged it.
func DownloadUpdate(ctx context.Context, run Runner, executable, version string) (string, error) {
	out, err := host{run: run}.exec(ctx, executable+" update download --version "+shell.Quote(version), nil)
	if err != nil {
		return "", err
	}
	return protocol.ReadDownload(out)
}

// InstallUpdate has the server replace itself with the staged release and
// restart, and returns how it restarted. It fails with ErrJobsRunning while
// jobs run.
func InstallUpdate(ctx context.Context, run Runner, executable, staged string) (string, error) {
	out, err := host{run: run}.exec(ctx, executable+" update install "+shell.Quote(staged), nil)
	if err != nil {
		return "", err
	}
	return protocol.ReadRestart(out), nil
}

// BuildServer builds the server in the checkout src for goos and goarch.
func BuildServer(ctx context.Context, src, goos, goarch, out string) error {
	cmd := sysenv.Command(ctx, src, []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"},
		"go", "build", "-trimpath", "-ldflags=-w -s", "-o", out, "./cmd/stack-orchestrator-server")
	if msg, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("could not build the server in %s: %s", src, strings.TrimSpace(string(msg)+"\n"+err.Error()))
	}
	return nil
}
