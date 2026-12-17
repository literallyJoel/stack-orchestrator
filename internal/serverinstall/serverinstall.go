// Package serverinstall installs a stack-orchestrator-server on a host the app
// reaches through a transport: to update the server it runs, or, for the ssh
// plugin, to put one on a host that has none.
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

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// ReleaseRepo is the GitHub repository whose releases hold the app and server.
const ReleaseRepo = "literallyJoel/stack-orchestrator"

// Runner runs a shell command line on the host, feeding it stdin, as a
// transport's Run does.
type Runner func(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error)

//go:embed install-server.sh
var installScript string

// ErrContractMismatch is the script's refusal of a server whose API differs
// from the app's.
var ErrContractMismatch = errors.New("the new server does not match the app")

type mismatchError struct{ error }

func (mismatchError) Is(target error) bool { return target == ErrContractMismatch }

// Install puts the server this app was made for (build) at executable on the
// host, a shell word: in place of the server the host runs, or, with
// newInstall, where the host has none yet. A release build installs its
// release; a development build builds the server from its checkout.
func Install(ctx context.Context, run Runner, executable string, build desktopapi.ServerBuild, newInstall bool) error {
	h := host{run: run, newInstall: newInstall}
	if build.Release != "" {
		url := "https://github.com/" + ReleaseRepo + "/releases/download/v" + build.Release
		_, err := h.script(ctx, nil, "download", executable, build.Contract, url)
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
	r, err := h.run(ctx, command, stdin)
	if err != nil {
		return "", err
	}
	if r.ExitCode == 0 {
		return r.Stdout, nil
	}
	err = errors.New(cmp.Or(strings.TrimSpace(r.Stderr), fmt.Sprintf("the install stopped with status %d", r.ExitCode)))
	if r.ExitCode == 3 {
		return "", mismatchError{err}
	}
	return "", err
}

func (h host) platform(ctx context.Context, executable string) (string, string, error) {
	out, err := h.script(ctx, nil, "platform", executable)
	if err != nil {
		return "", "", err
	}
	return parsePlatform(out)
}

// parsePlatform reads the GOOS and GOARCH from the script's platform output,
// which can follow whatever the login shell printed.
func parsePlatform(out string) (string, string, error) {
	for line := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "platform: "); ok {
			if goos, goarch, ok := strings.Cut(rest, " "); ok {
				return goos, goarch, nil
			}
		}
	}
	return "", "", errors.New("it did not report its platform")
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
