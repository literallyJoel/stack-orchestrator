// Command deploy-migrations is the deploy migrations plugin: a gate that runs
// a service's migration command with its newly built image before a rollout
// sends it traffic, and refuses the rollout if the command fails.
// Build it with `go build -o bin/deploy-migrations .`.
package main

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins"
)

// migration is what a stack's settings say to run.
type migration struct {
	Service string   `json:"service"`
	Command []string `json:"command"`
}

type settings struct {
	Stacks map[string]migration `json:"stacks"`
}

// gateRequest and gateResult are core.gate.Run's argument and result
// (core-api.md, "Gates").
type gateRequest struct {
	Stack struct {
		ID string `json:"id"`
	} `json:"stack"`
	Services []string `json:"services"`
	Job      string   `json:"job"`
}

type gateResult struct {
	Outcome string `json:"outcome"`
}

// Service is the plugin's gate and the methods its UI edits the settings with.
type Service struct {
	p *pluginsdk.Plugin
	// mu lets one change to the settings read and save them at a time.
	mu sync.Mutex
}

// run is the gate at swap.beforeSwitch. The deploy plugin's Blue-green
// strategy reports that point after the build and before it starts the new
// containers, and compose run starts the service's image by the name the
// build gave it, so the command runs with the new image while the old
// containers still serve. An error refuses, so the old ones keep serving.
func (s *Service) run(ctx context.Context, req gateRequest) (gateResult, error) {
	m, err := s.migration(ctx, req.Stack.ID)
	if err != nil {
		return gateResult{}, err
	}
	// The gate runs once for each service the stack swaps, and the migration
	// belongs to one of them.
	if m == nil || !slices.Contains(req.Services, m.Service) {
		return gateResult{Outcome: "allowed"}, nil
	}
	return gateResult{Outcome: "ran"}, s.p.Core.RunOneOff(ctx, req.Stack.ID, m.Service, m.Command, req.Job)
}

func main() {
	p := plugins.DeployMigrations.New()
	svc := &Service{p: p}
	p.OnConnect(func(ctx context.Context) error {
		_, err := svc.load(ctx)
		return err
	})
	p.Register(svc)
	p.Handle("core.gate.Run", svc.run)
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
