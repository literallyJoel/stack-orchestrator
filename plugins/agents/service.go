package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/agentcli"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/agents/internal/agentlogin"
)

// Service serves the plugin's agents.* methods. Each agent signs in to its own
// managed home, inside the app's folder, so the agents are separate from the
// machine's own sign-ins.
type Service struct {
	p      *pluginsdk.Plugin
	appDir string
	login  agentlogin.Manager
}

func newService(p *pluginsdk.Plugin) *Service {
	s := &Service{
		p: p,
		// The managed homes stay in the app's own folder, where the mcp plugin
		// also writes the agents' MCP configuration.
		appDir: p.AppDir(),
	}
	s.login.Emit = func(snap agentlogin.Snapshot) {
		if err := p.Emit("login", snap); err != nil {
			slog.Warn("A sign-in change could not be sent", "err", err)
		}
	}
	return s
}

func (s *Service) Status(ctx context.Context) []agentcli.Status {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return agentcli.DetectAll(ctx, s.appDir)
}

// Install runs an agent's install command as a job, in the user's login shell so
// npm is on the path. The UI asks the user to confirm the exact command first.
func (s *Service) Install(ctx context.Context, id string) (pluginsdk.Job, error) {
	a, err := lookupAgent(id)
	if err != nil {
		return pluginsdk.Job{}, err
	}
	if _, ok := sysenv.LookPath("npm"); !ok {
		return pluginsdk.Job{}, errors.New("npm is not installed. Install Node.js first, then try again")
	}
	home, _ := os.UserHomeDir()
	return s.p.RunJob(ctx, "install "+a.Name, jobs.Command(home, nil, sysenv.LoginShell(), "-l", "-c", a.Install))
}

// RunPrompt runs the agent on a prompt in a folder, signed in with its managed
// home, and returns when the agent ends. Its output goes into job, a running
// job the caller started, such as a handoff's.
func (s *Service) RunPrompt(ctx context.Context, id, folder, runtimeMode, model, prompt, job string) error {
	a, err := lookupAgent(id)
	if err != nil {
		return err
	}
	run, err := a.PromptCommand(s.appDir, folder, runtimeMode, model, prompt)
	if err != nil {
		return err
	}
	return run(ctx, s.p.Core.LogTo(job))
}

// Models lists the models the agent can use, for model fields. An empty list
// leaves the user free to type any model name.
func (s *Service) Models(ctx context.Context, id string) ([]string, error) {
	a, err := lookupAgent(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if models := agentcli.Models(ctx, a, s.appDir); models != nil {
		return models, nil
	}
	return []string{}, nil
}

func installed(id string) (agentcli.Agent, string, error) {
	a, err := lookupAgent(id)
	if err != nil {
		return a, "", err
	}
	binary, ok := sysenv.LookPath(a.Binary)
	if !ok {
		return a, "", fmt.Errorf("%s is not installed", a.Name)
	}
	return a, binary, nil
}

func lookupAgent(id string) (agentcli.Agent, error) {
	a, ok := agentcli.Lookup(id)
	if !ok {
		return a, fmt.Errorf("there is no agent called %s", id)
	}
	return a, nil
}

type loginCommand struct {
	agent  agentcli.Agent
	binary string
	env    []string
}

func (s *Service) prepareLogin(id string) (loginCommand, error) {
	a, binary, err := installed(id)
	if err != nil {
		return loginCommand{}, err
	}
	env, err := agentcli.Env(s.appDir, a)
	if err != nil {
		return loginCommand{}, err
	}
	return loginCommand{agent: a, binary: binary, env: env}, nil
}

func (s *Service) Login(id string) (agentlogin.Snapshot, error) {
	cmd, err := s.prepareLogin(id)
	if err != nil {
		return agentlogin.Snapshot{}, err
	}
	// The approval flow outlives this RPC.
	return s.login.Start(context.Background(), agentlogin.Spec{
		Agent: id, Name: cmd.agent.Name, Binary: cmd.binary, Args: cmd.agent.LoginArgs, Env: cmd.env,
	})
}

func (s *Service) LoginSubmit(id, code string) error {
	return s.login.Submit(id, code)
}

func (s *Service) LoginCancel(id string) {
	s.login.Cancel(id)
}

// Logout removes the sign-in from the agent's managed home. The machine's own
// sign-in is never touched.
func (s *Service) Logout(ctx context.Context, id string) error {
	a, _, err := installed(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return a.Logout(ctx, s.appDir)
}

// SignInCommand is the shell command line that runs the agent's own
// interactive sign-in inside its managed home. The client runs it in a terminal
// window, for when sign-in in the app is not allowed, such as where an
// organisation blocks device sign-in. The app never sees the credentials.
func (s *Service) SignInCommand(id string) (string, error) {
	cmd, err := s.prepareLogin(id)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(cmd.env)+1)
	for _, kv := range cmd.env {
		name, value, _ := strings.Cut(kv, "=")
		parts = append(parts, name+"="+shell.Quote(value))
	}
	argv := append([]string{cmd.binary}, cmd.agent.TerminalArgs...)
	return strings.Join(append(parts, shell.Join(argv)), " "), nil
}
