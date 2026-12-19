// Command provider is a handoff provider plugin for the server's tests, which
// contributes handoff.provider 0.1.0 (plugins/handoff/docs/handoff-provider.md).
// Its Start plans two runs: one that fails, then one labelled with the choice
// and run mode it was given. Run writes into the handoff's job and reports the
// outcome its data names.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

type mode struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type choice struct {
	Model string `json:"model"`
}

type request struct {
	RepoPath    string  `json:"repoPath"`
	RuntimeMode string  `json:"runtimeMode"`
	Choice      *choice `json:"choice"`
}

type attempt struct {
	Label string `json:"label"`
	Data  string `json:"data"`
}

func main() {
	p := pluginsdk.New("provider", "0.1.0")
	p.Handle("handoff.provider.Status", func() map[string]any {
		return map[string]any{"name": "Fake provider", "installed": true, "ready": true, "reason": ""}
	})
	p.Handle("handoff.provider.Options", func(repoPath string) map[string]any {
		return map[string]any{"modes": []mode{{"supervised", "Supervised"}}, "choice": choice{"saved"}, "folder": repoPath}
	})
	p.Handle("handoff.provider.Start", func(req request) []attempt {
		model := "saved"
		if req.Choice != nil {
			model = req.Choice.Model
		}
		return []attempt{{"first", "failed"}, {fmt.Sprintf("model %s in %s", model, req.RuntimeMode), "finished"}}
	})
	p.Handle("handoff.provider.Run", func(ctx context.Context, outcome, message, job string) (map[string]string, error) {
		first, _, _ := strings.Cut(message, "\n")
		if err := p.Core.LogJob(ctx, job, "ran "+outcome+": "+first); err != nil {
			return nil, err
		}
		return map[string]string{"outcome": outcome, "error": "it broke"}, nil
	})
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
