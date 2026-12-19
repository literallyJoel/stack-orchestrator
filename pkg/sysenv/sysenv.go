// Package sysenv finds and runs the external tools the app uses: git, docker,
// the agent command-line tools and t3. Apps started from Finder do not inherit
// the login shell's PATH, and nor do apps started from a Linux desktop's
// launcher on every distribution, so that PATH is read from the shell once and added,
// along with the places these tools are usually installed, and every command
// is looked up and run with the result.
package sysenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func toolDirs() []string {
	home, _ := os.UserHomeDir()
	return []string{
		"/opt/homebrew/bin",
		"/home/linuxbrew/.linuxbrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".docker", "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".opencode", "bin"),
		filepath.Join(home, ".t3", "bin"),
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
		"/snap/bin",
	}
}

// Path is the executable search path shared by LookPath and child processes.
func Path() string {
	dirs := append([]string{os.Getenv("PATH"), loginPath()}, toolDirs()...)
	return strings.Join(dirs, string(os.PathListSeparator))
}

// loginPath is the PATH the user's login shell sets up, which covers tools
// installed through version managers such as nvm. It is read once; Warm reads
// it early so the first command does not wait for the shell.
var loginPath = sync.OnceValue(func() string { return shellPath(loginShell()) })

// loginShell is the user's shell, or the system's default one when SHELL is
// unset or does not run.
func loginShell() string {
	if shell := os.Getenv("SHELL"); filepath.IsAbs(shell) && isExecutable(shell) {
		return shell
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

func Warm() { go loginPath() }

// pathMark surrounds the PATH in the shell's output, which can also hold
// whatever its startup files print.
const pathMark = "__STACK_ORCHESTRATOR_PATH__"

// shellPath asks shell, started as an interactive login shell, for its PATH.
// It returns "" when the shell fails or takes too long.
func shellPath(shell string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '%s%s%s' "$1" "$PATH" "$1"`, "sh", pathMark)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	_, rest, ok := strings.Cut(string(out), pathMark)
	if !ok {
		return ""
	}
	p, _, _ := strings.Cut(rest, pathMark)
	return p
}

func env(extra ...string) []string {
	env := make([]string, 0, len(os.Environ())+1+len(extra))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+Path())
	return append(env, extra...)
}

// LookPath returns the full path of an executable on the tools' PATH.
func LookPath(name string) (string, bool) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, filepath.IsAbs(name) && isExecutable(name)
	}
	for _, dir := range filepath.SplitList(Path()) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p := filepath.Join(dir, name); isExecutable(p) {
			return p, true
		}
	}
	return "", false
}

func isExecutable(p string) bool {
	_, err := exec.LookPath(p)
	return err == nil
}

// Command prepares name to run in dir with the tools' environment and extra
// KEY=VALUE entries. The executable is resolved on the tools' PATH, which
// exec.Command alone would not do.
func Command(ctx context.Context, dir string, extraEnv []string, name string, args ...string) *exec.Cmd {
	bin := name
	if p, ok := LookPath(name); ok {
		bin = p
	}
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204,G702 -- This launcher executes user-configured workspace commands or app-selected tools. Executables and arguments are passed separately.
	cmd.Dir = dir
	cmd.Env = env(extraEnv...)
	return cmd
}

// Error is a command that failed. Reason is what it printed on stderr, or its
// exit status when it printed nothing.
type Error struct {
	Command string
	Reason  string
}

func (e *Error) Error() string { return e.Command + ": " + e.Reason }

// Output runs a command and returns its stdout. A failure is an *Error.
func Output(ctx context.Context, dir string, extraEnv []string, name string, args ...string) (string, error) {
	cmd := Command(ctx, dir, extraEnv, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		reason := strings.TrimSpace(stderr.String())
		if reason == "" {
			reason = err.Error()
		}
		return stdout.String(), &Error{Command: strings.Join(append([]string{name}, args...), " "), Reason: reason}
	}
	return stdout.String(), nil
}
