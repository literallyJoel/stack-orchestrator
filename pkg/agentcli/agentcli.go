// Package agentcli knows the agent command-line tools the app can set up, and
// runs them with their own sign-in: each agent gets a home inside the app's
// config folder, so its sign-in is separate from the machine's. Everything that
// differs between agents is in its entry in Agents.
package agentcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/sysenv"
)

type Agent struct {
	ID         string
	Name       string
	Binary     string
	npmPackage string
	Docs       string
	// LoginArgs run the tool's sign-in inside the app. They print a link, and
	// often a one-time code, for the user to approve.
	LoginArgs []string
	authArgs  []string
	signedIn  func([]byte) (bool, string)
	// TerminalArgs run the tool's own interactive sign-in in a Terminal window.
	// Used when sign-in inside the app is blocked, so they are not the
	// device-code flows.
	TerminalArgs  []string
	logout        func(ctx context.Context, run runFunc) error
	headless      func(mode, model, prompt string) ([]string, error)
	models        func(context.Context, string, Agent) []string
	configEnv     string
	userSubdir    string
	managedSubdir string
	extraDirs     map[string]string
}

type runFunc func(ctx context.Context, args ...string) (string, error)

// Agents are the agents the app can set up. Their install commands come from each
// project's own install documentation.
var Agents = []Agent{claude, codex, opencode}

func byMode[T any](mode string, settings map[string]T) (T, error) {
	v, ok := settings[mode]
	if !ok {
		return v, fmt.Errorf("unknown run mode %q", mode)
	}
	return v, nil
}

func withModel(args []string, flag, model, prompt string) []string {
	if model != "" {
		args = append(args, flag, model)
	}
	return append(args, prompt)
}

func logoutWith(args ...string) func(context.Context, runFunc) error {
	return func(ctx context.Context, run runFunc) error {
		_, err := run(ctx, args...)
		return err
	}
}

func Lookup(id string) (Agent, bool) {
	for _, a := range Agents {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

// Home is the folder an agent keeps its sign-in and configuration in. It lives in
// the app's config folder, so the machine's own sign-in is never used or changed.
func Home(appDir, id string) string {
	return filepath.Join(appDir, "agents", id)
}

// Env is the environment an agent runs with, so it reads and writes its managed home
// rather than the machine's own. It creates the folders the tool expects to exist.
func Env(appDir string, a Agent) ([]string, error) {
	home := Home(appDir, a.ID)
	configDir := a.ManagedConfigDir(appDir)
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	env := []string{a.configEnv + "=" + configDir}
	for name, sub := range a.extraDirs {
		dir := filepath.Join(home, sub)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		env = append(env, name+"="+dir)
	}
	return env, nil
}

// ManagedConfigDir is the folder the agent reads its configuration from when
// the app runs it, inside its managed home.
func (a Agent) ManagedConfigDir(appDir string) string {
	return filepath.Join(Home(appDir, a.ID), a.managedSubdir)
}

// ConfigDir is the folder the agent reads its configuration from on this
// machine, which every tool that runs it, such as an agent app or a terminal,
// uses.
func (a Agent) ConfigDir() string {
	if dir := os.Getenv(a.configEnv); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, a.userSubdir)
}

func (a Agent) installArgv() []string {
	return []string{"npm", "install", "-g", a.npmPackage}
}

func (a Agent) InstallCommand() (pluginsdk.JobFunc, error) {
	argv := a.installArgv()
	npm, ok := sysenv.LookPath(argv[0])
	if !ok {
		return nil, errors.New("npm is not installed. Install Node.js first, then try again")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// npm uses /usr/bin/env node. Prefer its companion Node over another
	// version on the launcher's PATH, which can change the global install prefix.
	path := filepath.Dir(npm) + string(os.PathListSeparator) + sysenv.Path()
	return jobs.Command(home, []string{"PATH=" + path}, npm, argv[1:]...), nil
}

func (a Agent) PromptCommand(appDir, repo, mode, model, prompt string) (pluginsdk.JobFunc, error) {
	args, err := a.headless(mode, model, prompt)
	if err != nil {
		return nil, err
	}
	env, err := Env(appDir, a)
	if err != nil {
		return nil, err
	}
	return jobs.OutputCommand(repo, env, a.Binary, args...), nil
}

func (a Agent) run(ctx context.Context, appDir string, args ...string) (string, error) {
	env, err := Env(appDir, a)
	if err != nil {
		return "", err
	}
	return sysenv.Output(ctx, "", env, a.Binary, args...)
}

// Logout removes the sign-in from the agent's managed home. The machine's own
// sign-in is never touched.
func (a Agent) Logout(ctx context.Context, appDir string) error {
	run := func(ctx context.Context, args ...string) (string, error) { return a.run(ctx, appDir, args...) }
	if err := a.logout(ctx, run); err != nil {
		return fmt.Errorf("could not sign %s out: %w", a.Name, err)
	}
	return nil
}

type Status struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	Install   string `json:"install"`
	Docs      string `json:"docs"`
	// NpmFound is true when npm is available, which the install command needs.
	NpmFound bool `json:"npmFound"`
	// SignedIn is true when the agent's managed home is signed in. Account says whose.
	SignedIn bool   `json:"signedIn"`
	Account  string `json:"account"`
	// Home is the managed folder the sign-in is kept in.
	Home string `json:"home"`
}

func Detect(ctx context.Context, a Agent, appDir string) Status {
	install := a.installArgv()
	st := Status{ID: a.ID, Name: a.Name, Install: strings.Join(install, " "), Docs: a.Docs, Home: Home(appDir, a.ID)}
	_, st.NpmFound = sysenv.LookPath(install[0])
	path, ok := sysenv.LookPath(a.Binary)
	if !ok {
		return st
	}
	st.Installed = true
	st.Path = path
	st.Version = version(ctx, a, appDir)
	st.SignedIn, st.Account = signIn(ctx, a, appDir)
	return st
}

func DetectAll(ctx context.Context, appDir string) []Status {
	// Each CLI probes its own managed home. Give them the same deadline
	// and keep the configured display order.
	out := make([]Status, len(Agents))
	var wg sync.WaitGroup
	for i, a := range Agents {
		wg.Go(func() { out[i] = Detect(ctx, a, appDir) })
	}
	wg.Wait()
	return out
}

func version(ctx context.Context, a Agent, appDir string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// A tool can print setup warnings to stderr before its version on stdout.
	out, err := a.run(ctx, appDir, "--version")
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(line)
}

// signIn runs the tool's own status check in its managed home. It is read-only. A
// failure to run the check, a non-zero exit, or a report of no sign-in all count as
// signed out.
func signIn(ctx context.Context, a Agent, appDir string) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	env, err := Env(appDir, a)
	if err != nil {
		return false, ""
	}
	// Some tools report sign-in status on stderr.
	out, err := sysenv.Command(ctx, "", env, a.Binary, a.authArgs...).CombinedOutput()
	if err != nil {
		return false, ""
	}
	return a.signedIn(out)
}

// Models returns the suggestions or the tool's own list. An unavailable list
// leaves the user free to type any model name.
func Models(ctx context.Context, a Agent, appDir string) []string {
	return a.models(ctx, appDir, a)
}
