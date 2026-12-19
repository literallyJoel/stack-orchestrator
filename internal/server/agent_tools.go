package server

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/manifest"
	"github.com/literallyJoel/stack-orchestrator/pkg/review"
)

// pluginTools is the plugin host as the agents' tools use it.
type pluginTools interface {
	RunningManifests() []*manifest.Manifest
	FeatureLookup() host.FeatureLookup
	CallTool(ctx context.Context, tool string, input map[string]any) (json.RawMessage, error)
}

// agentTools runs the tools agents call, for the plugin that serves them to
// agents: the core's tools, and those the running plugins declare.
type agentTools struct {
	d       *Deps
	core    *coreTools
	plugins pluginTools
}

// declared returns the running plugins' tools whose feature, if they have
// one, is available, each with its effective "Ask first" default. It is read
// for every listing and call, so a plugin's tools come and go with its state
// and its features'.
func (a *agentTools) declared() []manifest.Tool {
	var out []manifest.Tool
	features := a.plugins.FeatureLookup()
	for _, pm := range a.plugins.RunningManifests() {
		if pm.MCP == nil {
			continue
		}
		on := map[string]bool{}
		for _, f := range features(pm) {
			on[f.ID] = f.Available
		}
		for _, t := range pm.MCP.Tools {
			if t.Feature != "" && !on[t.Feature] {
				continue
			}
			asks := t.AsksByDefault()
			t.AskFirst = &asks
			out = append(out, t)
		}
	}
	return out
}

// run runs the tool called name for the agent client, which the plugin
// relaying the call named, and records the call in the audit log. The tool
// sees the agent as its caller; the log keeps the plugin that relayed it.
func (a *agentTools) run(ctx context.Context, client, name string, input map[string]any) (json.RawMessage, error) {
	relay := identity.CallerFrom(ctx)
	ctx = identity.WithCaller(ctx, identity.Agent(client))
	badge, run := a.find(name)
	if run == nil {
		return nil, fmt.Errorf("there is no tool called %s", name)
	}
	result, err := run(ctx, input)
	entry := approvals.AuditEntry{Time: time.Now(), Client: client, Caller: string(relay), Tool: name, Tier: badge, Result: approvals.ResultOK, Outcome: "ok", Summary: review.Summarise(input)}
	if err != nil {
		entry.Result, entry.Outcome = approvals.ResultFailed, "failed: "+err.Error()
	}
	a.d.audit(entry)
	return result, err
}

// find returns the badge of the tool called name and how to run it, or a nil
// run when there is no such tool on offer.
func (a *agentTools) find(name string) (badge string, run func(context.Context, map[string]any) (json.RawMessage, error)) {
	for _, c := range coreapi.Tools() {
		if c.Name == name {
			return c.Badge, func(ctx context.Context, input map[string]any) (json.RawMessage, error) {
				return a.core.call(ctx, c.Method, input)
			}
		}
	}
	for _, t := range a.declared() {
		if t.Name == name {
			return t.Badge, func(ctx context.Context, input map[string]any) (json.RawMessage, error) {
				return a.plugins.CallTool(ctx, name, input)
			}
		}
	}
	return "", nil
}

// recentAudit returns the most recent calls, newest first.
func (a *agentTools) recentAudit(limit int) ([]approvals.AuditEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	return a.d.log().Recent(limit)
}
