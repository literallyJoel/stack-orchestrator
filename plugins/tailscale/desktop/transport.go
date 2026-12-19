package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/pkg/shell"
)

type target struct {
	Device string `json:"device"`
	User   string `json:"user"`
	Path   string `json:"path"`
}

var login = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]*[$]?$`)

func isLocal(s target) (bool, error) {
	switch {
	case s.Device == "":
		return false, errors.New("choose a Tailscale SSH device")
	case !login.MatchString(s.User):
		return false, errors.New("enter a login for the remote computer, such as ubuntu")
	case s.Path != "" && (!path.IsAbs(s.Path) || strings.ContainsAny(s.Path, "\x00\r\n")):
		return false, errors.New("enter the absolute path of the server executable")
	}
	return false, nil
}

// Resolve the saved stable device ID again for each operation. A name or
// address can be reassigned to another machine after a device is removed.
func (s target) destination(ctx context.Context) (string, error) {
	if _, err := isLocal(s); err != nil {
		return "", err
	}
	peers, err := devices(ctx)
	if err != nil {
		return "", err
	}
	for _, peer := range peers {
		if peer.ID == s.Device {
			return s.User + "@" + peer.Address, nil
		}
	}
	return "", errors.New("this device no longer offers Tailscale SSH on the current tailnet. Check its SSH policy or choose another device")
}

var advice = []desktopapi.Advice{
	{Contains: "Permission denied", Say: "Check the remote login and your tailnet’s SSH rules"},
	{Contains: "not found", Say: "Check that Stack Orchestrator is installed on the remote host or set its path under Advanced"},
	{Contains: "Host key verification failed", Say: "Check that this device still offers Tailscale SSH"},
}

func connect(ctx context.Context, s target, interactive bool) (desktopapi.Connection, error) {
	dest, err := s.destination(ctx)
	if err != nil {
		return desktopapi.Connection{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return desktopapi.Connection{}, err
	}
	server := "stack-orchestrator-server"
	if s.Path != "" {
		server = shell.Quote(s.Path)
	}
	mode := batchDial
	if interactive {
		mode = interactiveDial
	}
	return desktopapi.Connection{
		Command: []string{exe, mode, dest, "exec " + server + " dial"},
		Advice:  advice,
	}, nil
}

func run(ctx context.Context, s target, command string, stdin []byte) (desktopapi.RunResult, error) {
	dest, err := s.destination(ctx)
	if err != nil {
		return desktopapi.RunResult{}, err
	}
	var stdout, stderr strings.Builder
	code := ssh(ctx, dest, command, remoteCommand, bytes.NewReader(stdin), &stdout, &stderr)
	if ctx.Err() != nil {
		return desktopapi.RunResult{}, ctx.Err()
	}
	// OpenSSH reserves 255 for connection failures. Other nonzero statuses
	// belong to the remote command, which the updater needs to interpret.
	if code == 255 {
		message := cmp.Or(strings.TrimSpace(stderr.String()), "Tailscale SSH could not reach the server")
		return desktopapi.RunResult{}, errors.New(desktopapi.Explain(message, advice))
	}
	return desktopapi.RunResult{ExitCode: code, Stdout: stdout.String(), Stderr: stderr.String()}, nil
}

func terminalCommand(ctx context.Context, s target, command string) ([]string, error) {
	dest, err := s.destination(ctx)
	if err != nil {
		return nil, err
	}
	bin, err := cli()
	if err != nil {
		return nil, err
	}
	return []string{bin, "ssh", dest, "-t", "--", command}, nil
}
