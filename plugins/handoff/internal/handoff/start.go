package handoff

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/handoffprovider"
)

// Request is a handoff to start. Empty fields take the saved defaults.
type Request struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	// RepoPath is the repo folder, which the provider works in.
	RepoPath string `json:"repoPath"`
	// Provider is an agent's ID or a provider plugin's ID.
	Provider    string `json:"provider"`
	RuntimeMode string `json:"runtimeMode"`
	// Choice is a provider plugin's own choice for this run, from its
	// handoff.providerOptions fields. Its shape is the plugin's.
	Choice json.RawMessage `json:"choice"`
	// CLIModel is the model for the chosen command-line agent.
	CLIModel string `json:"cliModel"`
}

// Start works out every attempt the handoff makes and returns the job that
// runs them. The chain is the chosen provider, then the saved backups. A
// provider that cannot take the handoff is refused here when it is the only
// one, and skipped otherwise.
func Start(ctx context.Context, dir string, core Core, req Request) (pluginsdk.JobFunc, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("the handoff needs a prompt")
	}
	h, err := LoadSettings(dir)
	if err != nil {
		return nil, err
	}
	agents, err := listAgents(ctx, core)
	if err != nil {
		return nil, err
	}
	ids, err := core.Contributors(ctx, handoffprovider.Point)
	if err != nil {
		return nil, err
	}
	primary := cmp.Or(req.Provider, h.DefaultProvider)
	if primary == "" {
		plugins := pluginProviders(ctx, core, ids)
		primary = defaultProvider(h, append(plugins, agentProviders(agents)...))
	}
	if primary == "" {
		return nil, errors.New("no provider is ready; set up an agent in Settings → Agent tools")
	}
	// A mode chosen for this run is kept as chosen; the saved one may be lowered.
	modeChosen := req.RuntimeMode != ""
	if !modeChosen {
		req.RuntimeMode = h.RuntimeMode
	}
	providers := withBackups(primary, h.BackupProviders)
	var attempts []attempt
	var skipped []string
	for _, p := range providers {
		request := req
		if p != primary {
			request.Choice, request.CLIModel = nil, ""
		}
		var more []attempt
		var err error
		switch a, isAgent := findAgent(agents, p); {
		case isAgent:
			more, err = cliAttempts(core, a, request, h.CLIModels[p])
		case slices.Contains(ids, p):
			more, err = pluginAttempts(ctx, core, p, request, modeChosen)
		default:
			err = fmt.Errorf("%q is not a command-line agent or a running plugin's provider", p)
		}
		if err != nil && len(providers) == 1 {
			return nil, err
		}
		if err != nil {
			skipped = append(skipped, name(agents, p)+" is skipped: "+err.Error())
		}
		attempts = append(attempts, more...)
	}
	return func(ctx context.Context, log func(string)) error {
		for _, s := range skipped {
			log(s)
		}
		return run(ctx, log, req.Prompt, attempts)
	}, nil
}

// The empty primary model means the agent's default. It still gets a turn.
func withBackups(primary string, backups []string) []string {
	out := []string{primary}
	for _, backup := range backups {
		if len(out) > MaxBackups {
			break
		}
		if !slices.Contains(out, backup) {
			out = append(out, backup)
		}
	}
	return out
}
