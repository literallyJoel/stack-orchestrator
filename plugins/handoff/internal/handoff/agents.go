package handoff

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// The command-line agents are the plugin's own provider. The agents plugin
// installs them, signs them in, and runs them for a handoff.

// agent is a command-line agent, as agents.Status lists it.
type agent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	SignedIn  bool   `json:"signedIn"`
}

func listAgents(ctx context.Context, core Core) ([]agent, error) {
	var out []agent
	err := core.Call(ctx, "agents.Status", &out)
	return out, err
}

func findAgent(agents []agent, id string) (agent, bool) {
	if i := slices.IndexFunc(agents, func(a agent) bool { return a.ID == id }); i >= 0 {
		return agents[i], true
	}
	return agent{}, false
}

// name is an agent's name, or the ID of another provider.
func name(agents []agent, id string) string {
	if a, ok := findAgent(agents, id); ok {
		return a.Name
	}
	return id
}

// agentProviders lists every agent, set up or not, so it can be set up from
// the list.
func agentProviders(agents []agent) []ProviderStatus {
	out := make([]ProviderStatus, 0, len(agents))
	for _, a := range agents {
		p := ProviderStatus{ID: a.ID, Name: a.Name, Ready: a.Installed && a.SignedIn}
		switch {
		case !a.Installed:
			p.Note = "Install in Agent tools"
		case !a.SignedIn:
			p.Note = "Open Agent tools to sign in"
		}
		out = append(out, p)
	}
	return out
}

func cliAttempts(core Core, a agent, req Request, saved CLIModels) ([]attempt, error) {
	if req.RepoPath == "" {
		return nil, errors.New("this handoff needs the repo folder")
	}
	mode := req.RuntimeMode
	primary := cmp.Or(strings.TrimSpace(req.CLIModel), saved.Model)
	models := withBackups(primary, saved.Backups)
	var out []attempt
	for _, model := range models {
		label := a.Name + " (" + model + ")"
		if model == "" {
			label = a.Name + " (its default model)"
		}
		out = append(out, attempt{
			label: label,
			run: func(ctx context.Context, log func(string), message string) error {
				log("Running " + label + " in " + req.RepoPath + ".")
				return core.Call(ctx, "agents.RunPrompt", nil, a.ID, req.RepoPath, mode, model, message, pluginsdk.JobID(ctx))
			},
		})
	}
	return out, nil
}
