package main

import (
	"context"
	"encoding/json"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/handoff/internal/handoff"
)

// Service serves the plugin's handoff.* methods. The handoff settings are kept
// in the plugin's data folder.
type Service struct {
	p *pluginsdk.Plugin
}

// Overview returns where handoffs go: the saved choices, every provider and
// whether it is ready, and the default the buttons use.
func (s *Service) Overview(ctx context.Context) (handoff.Overview, error) {
	return handoff.Load(ctx, s.p.DataDir(), s.p.Core)
}

func (s *Service) SetSettings(ctx context.Context, h handoff.Settings) error {
	return handoff.SaveSettings(ctx, s.p.DataDir(), s.p.Core, h)
}

// Options returns what a handoff of the repo to a provider plugin can choose
// from, as the plugin gives it.
func (s *Service) Options(ctx context.Context, provider, repoPath string) (json.RawMessage, error) {
	return handoff.Options(ctx, s.p.Core, provider, repoPath)
}

// Start starts a handoff as a job. Empty fields of the request take the saved
// defaults.
func (s *Service) Start(ctx context.Context, req handoff.Request) (pluginsdk.Job, error) {
	run, err := handoff.Start(ctx, s.p.DataDir(), s.p.Core, req)
	if err != nil {
		return pluginsdk.Job{}, err
	}
	return s.p.RunJob(ctx, "handoff: "+req.Title, run)
}
