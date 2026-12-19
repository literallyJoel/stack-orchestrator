package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/handoffprovider"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// Core is the core API the plugin uses: the point's contributors, and the
// agents plugin's methods. *pluginsdk.Core is one.
type Core interface {
	Contributors(ctx context.Context, point string) ([]string, error)
	CallContributor(ctx context.Context, plugin, method string, result any, args ...any) error
	Call(ctx context.Context, method string, result any, args ...any) error
}

func pluginProviders(ctx context.Context, core Core, ids []string) []ProviderStatus {
	out := []ProviderStatus{}
	for _, id := range ids {
		var st handoffprovider.Status
		if err := core.CallContributor(ctx, id, handoffprovider.StatusMethod, &st); err != nil {
			out = append(out, ProviderStatus{ID: id, Name: id, Plugin: true, Note: err.Error()})
		} else if st.Installed {
			out = append(out, ProviderStatus{ID: id, Name: st.Name, Plugin: true, Ready: st.Ready, Note: st.Reason})
		}
	}
	return out
}

// Options returns what a handoff of the repo to a plugin's provider can choose
// from, as the provider gives it, for the handoff form and the provider's
// handoff.providerOptions fields.
func Options(ctx context.Context, core Core, provider, repoPath string) (json.RawMessage, error) {
	var out json.RawMessage
	err := core.CallContributor(ctx, provider, handoffprovider.OptionsMethod, &out, repoPath)
	return out, err
}

func pluginAttempts(ctx context.Context, core Core, id string, req Request, modeChosen bool) ([]attempt, error) {
	r := handoffprovider.Request[json.RawMessage]{
		Title: req.Title, RepoPath: req.RepoPath, RuntimeMode: req.RuntimeMode,
		ModeChosen: modeChosen, Choice: req.Choice,
	}
	var planned []handoffprovider.Attempt[json.RawMessage]
	if err := core.CallContributor(ctx, id, handoffprovider.StartMethod, &planned, r); err != nil {
		return nil, err
	}
	out := make([]attempt, len(planned))
	for i, a := range planned {
		out[i] = attempt{
			label: a.Label,
			// The plugin writes the run's progress into the handoff's job.
			run: func(ctx context.Context, _ func(string), message string) error {
				var res handoffprovider.Result
				if err := core.CallContributor(ctx, id, handoffprovider.RunMethod, &res, a.Data, message, pluginsdk.JobID(ctx)); err != nil {
					if ctx.Err() != nil {
						return err
					}
					// The run may have started before the call failed.
					return unconfirmedRun{err}
				}
				switch res.Outcome {
				case handoffprovider.Finished:
					return nil
				case handoffprovider.Stopped:
					return errStopped
				case handoffprovider.Unconfirmed:
					return unconfirmedRun{errors.New(res.Error)}
				case handoffprovider.Failed:
					return errors.New(res.Error)
				default:
					return unconfirmedRun{fmt.Errorf("%s returned an unknown handoff outcome %q", id, res.Outcome)}
				}
			},
		}
	}
	return out, nil
}
