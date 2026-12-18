package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/serverinstall"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

const (
	updateTimeout     = 10 * time.Minute
	serverUpdateEvent = "server-update:progress"
)

// ServerUpdate describes a connected server from another build than this app,
// and which of the two to update so they match.
type ServerUpdate struct {
	AppVersion    string `json:"appVersion"`
	ServerVersion string `json:"serverVersion"`
	// Required is set when the server's API differs from the app's, so the
	// app cannot use the server until one of them is updated. Otherwise the
	// update is only offered.
	Required bool `json:"required"`
	// UpdateApp is set when the server runs a newer release than this app:
	// the app is updated to the server's release, whose page is ReleaseURL.
	// Otherwise the server is updated to this app's build.
	UpdateApp  bool   `json:"updateApp"`
	ReleaseURL string `json:"releaseUrl,omitempty"`
	// Automatic is true when the app can update the server itself: by
	// installing its own release through the server's transport, or by
	// restarting the server on this computer with this app's binary.
	Automatic bool `json:"automatic"`
	// Manual says how to update the server by hand when Automatic is false.
	Manual string `json:"manual,omitempty"`
	// Source is the checkout a development build builds a remote server from.
	Source string `json:"source,omitempty"`
}

// blocks reports whether u keeps the app from using the server.
func (u *ServerUpdate) blocks() bool { return u != nil && u.Required }

// serverUpdate returns what is needed for a server that said hello to an app
// of release app (server.ReleaseVersion), or nil when the server runs the
// build the app was made for. A release server on another computer and a
// release app compare versions, and the older one is updated; any other pair
// compares only the APIs they were built with.
func serverUpdate(t Target, hello rpc.Hello, app string) *ServerUpdate {
	u := &ServerUpdate{AppVersion: server.Version(), ServerVersion: hello.Version, Required: hello.Contract != serverContract, Automatic: true}
	remote := release.AppVersion(hello.Version)
	if !t.isThisComputer() && app != "" && remote != "" && remote != app {
		newer, err := release.Newer(remote, app)
		u.UpdateApp = err == nil && newer
		target := app
		if u.UpdateApp {
			target = remote
		}
		u.ReleaseURL = release.GitHub.PageURL(release.Tag(target))
		return u
	}
	if !u.Required {
		return nil
	}
	if !t.isThisComputer() && app == "" {
		u.Source = buildSource()
		if u.Source == "" {
			u.Automatic = false
			u.Manual = fmt.Sprintf("This app is a development build, so there is no release to install. Build the server from the same revision with `CGO_ENABLED=0 go build -o stack-orchestrator-server ./cmd/stack-orchestrator-server`, setting GOOS and GOARCH for %s. Replace %s there with it, then run `stack-orchestrator-server stop`, or restart its service, and reconnect.", t.label(), hello.Executable)
		}
	}
	return u
}

// sourceDir is the checkout a development build was made from. The build
// sets it (see build/go-flags.sh).
var sourceDir string

// buildSource returns the checkout this development build can build its
// server from, or "" when it has none or Go is not installed.
func buildSource() string {
	if sourceDir == "" || server.ReleaseVersion() != "" {
		return ""
	}
	mod, err := os.ReadFile(filepath.Join(sourceDir, "go.mod")) // #nosec G304 -- Reads the checkout the build recorded.
	if err != nil || !strings.HasPrefix(string(mod), "module github.com/literallyJoel/stack-orchestrator\n") {
		return ""
	}
	if _, err := os.Stat(filepath.Join(sourceDir, "cmd", "stack-orchestrator-server")); err != nil {
		return ""
	}
	if _, ok := sysenv.LookPath("go"); !ok {
		return ""
	}
	return sourceDir
}

// UpdateStep is a step of a server update, as the UI shows it.
type UpdateStep struct {
	Label string `json:"label"`
	// State is pending, running, done or failed.
	State string `json:"state"`
	// Detail says what a step that is done found, or why it failed.
	Detail string `json:"detail,omitempty"`
}

// ServerUpdateProgress is sent as serverUpdateEvent at each step of
// UpdateServer.
type ServerUpdateProgress struct {
	// Server names the server being updated, and Version what to.
	Server  string       `json:"server"`
	Version string       `json:"version"`
	Steps   []UpdateStep `json:"steps"`
	// JobsRunning is set when the update stopped because jobs are running on
	// the server.
	JobsRunning bool `json:"jobsRunning,omitempty"`
}

// updateStep is a step of a server update: what the UI calls it, and what it
// does, which returns what it found.
type updateStep struct {
	label string
	run   func(context.Context) (string, error)
}

// UpdateServer makes the connected server run this app's build, then
// reconnects, sending each step's progress as serverUpdateEvent. On another
// computer it installs the matching release, or a development build's server,
// through the server's transport. On this computer it stops the other build's
// server, so this app starts its own.
// Return the final steps with the reply. The last progress event may still
// be queued in the desktop runtime when the caller stops listening.
func (s *ConnectionService) UpdateServer() (ServerUpdateProgress, error) {
	if !s.updating.TryLock() {
		return ServerUpdateProgress{}, errors.New("the server is already being updated")
	}
	defer s.updating.Unlock()
	s.c.mu.Lock()
	session := s.c.client
	s.c.mu.Unlock()
	if session == nil {
		return ServerUpdateProgress{}, errors.New("the server is not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()

	steps := s.updateSteps(session)
	p := ServerUpdateProgress{Server: session.state.Target.label(), Version: server.Version()}
	for _, step := range steps {
		p.Steps = append(p.Steps, UpdateStep{Label: step.label, State: "pending"})
	}
	// Each sends a copy, as the steps go on changing.
	send := func() {
		sent := p
		sent.Steps = slices.Clone(p.Steps)
		s.progress(sent)
	}
	for i, step := range steps {
		p.Steps[i].State = "running"
		send()
		detail, err := step.run(ctx)
		if err != nil {
			p.Steps[i].State, p.Steps[i].Detail = "failed", err.Error()
			p.JobsRunning = errors.Is(err, serverinstall.ErrJobsRunning)
			return p, nil
		}
		p.Steps[i].State, p.Steps[i].Detail = "done", detail
	}
	return p, nil
}

// updateSteps returns the steps that update the session's server to this
// app's build.
func (s *ConnectionService) updateSteps(session *serverSession) []updateStep {
	reconnect := updateStep{"Reconnect and confirm the version", func(ctx context.Context) (string, error) {
		if err := s.Retry(); err != nil {
			return "", err
		}
		now, err := s.c.current(ctx)
		if err != nil {
			return "", err
		}
		if now.state.Update != nil {
			return "", fmt.Errorf("the server still runs %s", now.state.ServerVersion)
		}
		return "It runs " + now.state.ServerVersion + ".", nil
	}}
	t := session.state.Target
	if t.isThisComputer() {
		return []updateStep{{"Stop the other version’s server", func(ctx context.Context) (string, error) {
			if err := session.Call(ctx, "ServerService.Stop", nil, false); err != nil {
				return "", err
			}
			// Once it has gone, the connection starts this app's own server,
			// so waiting for the folder to be free could wait for ever.
			select {
			case <-session.Done():
				return "", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}}, reconnect}
	}

	hello := session.Hello()
	run := func(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error) {
		return session.transport.Run(ctx, t.Settings, updateCommand(hello, command), stdin)
	}
	exe := shell.Quote(hello.Executable)
	build := serverBuild()
	if build.Release == "" || release.AppVersion(hello.Version) == "" {
		// A development build on either side: install the whole server.
		label := "Download and install " + server.Version() + " on the server"
		if build.Release == "" {
			label = "Build the server from " + build.Source + " and install it"
		}
		return []updateStep{{label, func(ctx context.Context) (string, error) {
			return "", serverinstall.Install(ctx, run, exe, build, false)
		}}, reconnect}
	}

	// Two releases: the server updates itself, one step at a time.
	var staged string
	return []updateStep{
		{"Check the server and its jobs", func(ctx context.Context) (string, error) {
			check, err := serverinstall.CheckUpdate(ctx, run, exe)
			if err == nil && check.Jobs > 0 {
				err = fmt.Errorf("%w: %d running. Wait for them to finish, or cancel them, then try again", serverinstall.ErrJobsRunning, check.Jobs)
			}
			if err != nil {
				return "", err
			}
			return "It runs " + check.Running + ", with no jobs running.", nil
		}},
		{"Download and verify " + server.Version() + " on the server", func(ctx context.Context) (string, error) {
			var err error
			staged, err = serverinstall.DownloadUpdate(ctx, run, exe, build.Release)
			return "It matches the release’s checksum.", err
		}},
		{"Install it and restart the server", func(ctx context.Context) (string, error) {
			_, err := serverinstall.InstallUpdate(ctx, run, exe, staged)
			return "Installed " + server.Version() + ".", err
		}},
		reconnect,
	}
}

// The login shell used for an update does not inherit the environment of
// the connected server. Its launcher may have selected a different profile.
func updateCommand(hello rpc.Hello, command string) string {
	return fmt.Sprintf("STACK_ORCHESTRATOR_DIR=%s STACK_ORCHESTRATOR_UPDATE_PID=%d %s",
		shell.Quote(hello.AppDir), hello.PID, command)
}

// serverBuild is the server this app was made for, which updates and the ssh
// plugin's installs put on a host.
func serverBuild() desktopapi.ServerBuild {
	return desktopapi.ServerBuild{Release: server.ReleaseVersion(), Contract: serverContract, Source: buildSource()}
}
