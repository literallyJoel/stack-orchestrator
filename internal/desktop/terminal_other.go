//go:build !darwin

package desktop

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// terminals are the terminal emulators tried in turn, with the arguments that
// come before the command to run. x-terminal-emulator is the one Debian and
// Ubuntu set as the default.
var terminals = []struct {
	name string
	args []string
}{
	{"x-terminal-emulator", []string{"-e"}},
	{"gnome-terminal", []string{"--"}},
	{"ptyxis", []string{"--"}},
	{"kgx", []string{"--"}},
	{"konsole", []string{"-e"}},
	{"xfce4-terminal", []string{"-x"}},
	{"kitty", nil},
	{"alacritty", []string{"-e"}},
	{"foot", nil},
	{"wezterm", []string{"start", "--"}},
	{"xterm", []string{"-e"}},
}

// openTerminal runs a shell command line in a new terminal window. TERMINAL,
// when set, names the terminal to use; it is given the command after -e, as
// most terminals accept. The window stays open after the command finishes so
// its output can be read.
func openTerminal(command string) error {
	script := command + `; printf '\nPress Enter to close this window.'; read _`
	argv := []string{"/bin/sh", "-c", script}
	if name := strings.TrimSpace(os.Getenv("TERMINAL")); name != "" {
		if bin, ok := sysenv.LookPath(name); ok {
			return start(bin, append([]string{"-e"}, argv...))
		}
	}
	for _, t := range terminals {
		if bin, ok := sysenv.LookPath(t.name); ok {
			return start(bin, append(append([]string{}, t.args...), argv...))
		}
	}
	return fmt.Errorf("no terminal app was found. Install one such as GNOME Terminal, Konsole or xterm, or set TERMINAL to the one you use")
}

// start launches the terminal without waiting for its window to close.
func start(bin string, args []string) error {
	cmd := sysenv.Command(context.Background(), "", nil, bin, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open a terminal: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
