package coreapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// AgentTools serves the methods of a plugin that offers agents the tools, as
// the MCP plugin does, beside tools.list. All of them need the agentCalls
// capability, since the plugin then acts as the agents it relays.
type AgentTools struct {
	api *API
	// plugins are the tools the running plugins declare in mcp.tools.
	plugins func() []manifest.Tool
	// approve asks the user to allow the agent's call of a tool.
	approve func(ctx context.Context, client, tool, badge, summary string) bool
	// call runs a core tool or a plugin's tool as the agent client.
	call func(ctx context.Context, client, tool string, input map[string]any) (json.RawMessage, error)
	// audit returns the most recent audit entries, newest first.
	audit func(limit int) ([]approvals.AuditEntry, error)
}

// NewAgentTools returns the agent tools API, which checks capabilities with
// api.
func NewAgentTools(api *API, plugins func() []manifest.Tool, approve func(ctx context.Context, client, tool, badge, summary string) bool, call func(ctx context.Context, client, tool string, input map[string]any) (json.RawMessage, error), audit func(limit int) ([]approvals.AuditEntry, error)) *AgentTools {
	return &AgentTools{api: api, plugins: plugins, approve: approve, call: call, audit: audit}
}

func (t *AgentTools) Register(srv *rpc.Server) {
	srv.Handle("tools.plugins", t.listPlugins)
	srv.Handle("tools.approve", t.askApproval)
	srv.Handle("tools.call", t.callTool)
	srv.Handle("tools.audit", t.recentAudit)
}

func (t *AgentTools) listPlugins(ctx context.Context) ([]manifest.Tool, error) {
	if _, err := t.api.requireCapability(ctx, "agentCalls"); err != nil {
		return nil, err
	}
	return t.plugins(), nil
}

func (t *AgentTools) askApproval(ctx context.Context, client, tool, badge, summary string) (bool, error) {
	if err := t.require(ctx, client); err != nil {
		return false, err
	}
	if badge != "reversible" && badge != "interrupting" {
		return false, fmt.Errorf("badge must be reversible or interrupting, not %q", badge)
	}
	return t.approve(ctx, client, tool, badge, summary), nil
}

func (t *AgentTools) callTool(ctx context.Context, client, name string, input map[string]any) (json.RawMessage, error) {
	if err := t.require(ctx, client); err != nil {
		return nil, err
	}
	return t.call(ctx, client, name, input)
}

func (t *AgentTools) recentAudit(ctx context.Context, limit int) ([]approvals.AuditEntry, error) {
	if _, err := t.api.requireCapability(ctx, "agentCalls"); err != nil {
		return nil, err
	}
	return t.audit(limit)
}

// require checks that the plugin may act as the agent client.
func (t *AgentTools) require(ctx context.Context, client string) error {
	if _, err := t.api.requireCapability(ctx, "agentCalls"); err != nil {
		return err
	}
	if client == "" {
		return errors.New("a call for an agent needs the agent's name")
	}
	return nil
}
