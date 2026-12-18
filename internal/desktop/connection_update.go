package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/serverinstall"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

const updateTimeout = 5 * time.Minute

// ServerUpdate describes a connected server from another build than this app.
// The app cannot use it until the server runs the same build.
type ServerUpdate struct {
	AppVersion    string `json:"appVersion"`
	ServerVersion string `json:"serverVersion"`
	// Automatic is true when the app can update the server itself: by
	// installing its own release through the server's transport, or by
	// restarting the server on this computer with this app's binary.
	Automatic bool `json:"automatic"`
	// Manual says how to update the server by hand when Automatic is false.
	Manual string `json:"manual,omitempty"`
	// Source is the checkout a development build builds a remote server from.
	Source string `json:"source,omitempty"`
}

// serverUpdate returns what is needed for a server that said hello, or nil
// when it runs the build this app was made for.
func serverUpdate(t Target, hello rpc.Hello) *ServerUpdate {
	if hello.Contract == serverContract {
		return nil
	}
	u := &ServerUpdate{AppVersion: server.Version(), ServerVersion: hello.Version, Automatic: true}
	if !t.isThisComputer() && server.ReleaseVersion() == "" {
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

// UpdateServer makes the connected server run this app's build, then
// reconnects. On another computer it installs the matching release, through
// the server's transport, and restarts the server. On this computer it stops
// the other build's server, so this app starts its own.
func (s *ConnectionService) UpdateServer() error {
	c := s.c
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return errors.New("the server is not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	if !client.state.Target.isThisComputer() {
		if err := updateRemoteServer(ctx, client); err != nil {
			return err
		}
	} else {
		if err := client.Call(ctx, "ServerService.Stop", nil, false); err != nil {
			return err
		}
		if err := server.WaitStopped(ctx, c.appDir); err != nil {
			return err
		}
	}
	return s.Retry()
}

// serverBuild is the server this app was made for, which updates and the ssh
// plugin's installs put on a host.
func serverBuild() desktopapi.ServerBuild {
	return desktopapi.ServerBuild{Release: server.ReleaseVersion(), Contract: serverContract, Source: buildSource()}
}

// updateRemoteServer installs this app's server on the session's host, in
// place of the program the server runs, and restarts it there.
func updateRemoteServer(ctx context.Context, session *serverSession) error {
	t := session.state.Target
	run := func(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error) {
		return session.transport.Run(ctx, t.Settings, command, stdin)
	}
	// The script reads the server as a shell word, as a server command is.
	err := serverinstall.Install(ctx, run, shell.Quote(session.Hello().Executable), serverBuild(), false)
	if err != nil {
		return fmt.Errorf("could not update the server on %s: %w", t.label(), err)
	}
	return nil
}
