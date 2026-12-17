package main

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/editor"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// defaultServerCommand runs the server on the host, found on the login
// shell's PATH.
const defaultServerCommand = "stack-orchestrator-server"

type sshSettings struct {
	// Host is the SSH destination, such as user@vps or a Host from ~/.ssh/config.
	Host    string `json:"host"`
	Command string `json:"command,omitempty"`
}

func parseSSH(raw json.RawMessage) (sshSettings, error) {
	var s sshSettings
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, fmt.Errorf("the SSH settings could not be read: %w", err)
		}
	}
	s.Host, s.Command = strings.TrimSpace(s.Host), strings.TrimSpace(s.Command)
	switch {
	case s.Host == "":
		return s, errors.New("enter the SSH host, such as you@your-vps or a Host from ~/.ssh/config")
	case strings.HasPrefix(s.Host, "-") || strings.ContainsAny(s.Host, " \t\r\n'\""):
		return s, fmt.Errorf("%q is not an SSH host", s.Host)
	case strings.ContainsAny(s.Command, "\r\n"):
		return s, errors.New("the server command must be one line")
	}
	return s, nil
}

// sshTransport reaches servers with the system's OpenSSH. In an interactive
// connection it asks for passphrases and host keys through the app's prompts,
// by acting as ssh's askpass program.
type sshTransport struct {
	// askpass is the socket the plugin answers askpass questions on.
	askpass string
	// app is the app's desktop API, which installing the server asks the user
	// through, and progress reports to the UI.
	app      caller
	progress func(line string)
}

type destination struct {
	sshSettings
	bin string
}

func resolve(raw json.RawMessage) (destination, error) {
	s, err := parseSSH(raw)
	if err != nil {
		return destination{}, err
	}
	bin, ok := sysenv.LookPath("ssh")
	if !ok {
		return destination{}, errors.New("ssh is not installed")
	}
	return destination{s, bin}, nil
}

// Both dial and the installer need the remote profile's PATH, including
// ~/.local/bin. Keep the command a single login-shell argument.
func (s destination) command(command string, interactive bool, options ...string) []string {
	batchMode := "yes"
	if interactive {
		batchMode = "no"
	}
	args := []string{s.bin, "-T", "-o", "BatchMode=" + batchMode, "-o", "ConnectTimeout=15"}
	args = append(args, options...)
	return append(args, "--", s.Host, "sh -lc "+shell.Quote(command))
}

func (t sshTransport) Connect(raw json.RawMessage, interactive bool) (desktopapi.Connection, error) {
	s, err := resolve(raw)
	if err != nil {
		return desktopapi.Connection{}, err
	}
	dial := "exec " + cmp.Or(s.Command, defaultServerCommand) + " dial"
	c := desktopapi.Connection{
		Command: s.command(dial, interactive, "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3"),
		Advice:  s.advice(),
	}
	if interactive {
		exe, err := os.Executable()
		if err != nil {
			return desktopapi.Connection{}, err
		}
		c.Env = map[string]string{"SSH_ASKPASS": exe, "SSH_ASKPASS_REQUIRE": "force", askpassSocketEnv: t.askpass}
	}
	return c, nil
}

func (sshTransport) Run(ctx context.Context, raw json.RawMessage, command string, stdin []byte) (desktopapi.RunResult, error) {
	s, err := resolve(raw)
	if err != nil {
		return desktopapi.RunResult{}, err
	}
	return s.run(ctx, command, stdin)
}

func (s destination) run(ctx context.Context, command string, stdin []byte) (desktopapi.RunResult, error) {
	args := s.command(command, false)
	cmd := exec.CommandContext(ctx, s.bin, args[1:]...) // #nosec G204 -- Resolves OpenSSH on the local tool PATH and passes the endpoint as separate arguments.
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := desktopapi.RunResult{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	// ssh exits with 255 when it could not run the command at all.
	case errors.As(err, &exit) && exit.ExitCode() != 255:
		r.ExitCode = exit.ExitCode()
	case err != nil:
		return r, errors.New(desktopapi.Explain(cmp.Or(strings.TrimSpace(r.Stderr), err.Error()), s.advice()))
	}
	return r, nil
}

func (sshTransport) TerminalCommand(raw json.RawMessage, command string) ([]string, error) {
	s, err := parseSSH(raw)
	if err != nil {
		return nil, err
	}
	return []string{"ssh", "-t", "--", s.Host, command}, nil
}

// EditorAddress gives each editor's SSH remote, which signs in with the same
// SSH configuration the app uses.
func (sshTransport) EditorAddress(raw json.RawMessage, id string) (*string, error) {
	s, err := parseSSH(raw)
	if err != nil {
		return nil, err
	}
	var address string
	switch id {
	case editor.VSCode:
		address = "ssh-remote+" + s.Host
	case editor.Zed:
		address = "ssh://" + s.Host
	default:
		return nil, nil
	}
	return &address, nil
}

// IsLocal checks the settings, as every call does, since the app calls it
// when a server is saved.
func (sshTransport) IsLocal(raw json.RawMessage) (bool, error) {
	_, err := parseSSH(raw)
	return false, err
}

// The transport API passes advice as text. The server picker recognises
// this action in an error and offers the matching installer.
//
//go:embed install-offer.txt
var installOffer string

func (s destination) advice() []desktopapi.Advice {
	const picker = "Connect from the server picker "
	install := "The server is not installed on " + s.Host + ". Edit the server and choose " + strings.TrimSpace(installOffer) + ", or set the server command to its full path"
	return []desktopapi.Advice{
		{Contains: "Host key verification failed", Say: picker + "to verify the host key"},
		{Contains: "Permission denied", Say: picker + "if your key or account requires authentication"},
		{Contains: "not found", Say: install},
		{Contains: "No such file", Say: install},
	}
}
