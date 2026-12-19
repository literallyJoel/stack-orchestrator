package server

import (
	"context"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/pkg/review"
)

// ApprovalService holds the requests waiting for the user, whether an agent's
// tool call or a plugin's action, and takes the user's answers.
type ApprovalService struct{ d *Deps }

// Pending lists the requests waiting for the user.
func (a *ApprovalService) Pending() []approvals.Request {
	return a.d.approvals.Pending()
}

func (a *ApprovalService) Decide(id string, approve bool) error {
	return a.d.approvals.Decide(id, approve)
}

// request is core API approvals.request: it asks the user to allow a plugin's
// action, waits for the answer, and records it in the audit log.
func (a *ApprovalService) request(ctx context.Context, action, badge, summary string) bool {
	caller := identity.CallerFrom(ctx)
	plugin := caller.PluginID()
	approved := a.d.approvals.Approve(ctx, approvals.Request{
		ID: review.NewID(), Tool: action, Client: plugin, Caller: string(caller), Plugin: plugin, Badge: badge, Summary: summary, Asked: time.Now(),
	})
	entry := approvals.AuditEntry{Time: time.Now(), Client: plugin, Caller: string(caller), Tool: action, Tier: badge, Summary: review.Abbreviate(summary), Result: approvals.ResultOK, Outcome: "approved by you"}
	if !approved {
		entry.Result, entry.Outcome = approvals.ResultDeclined, "declined by you"
	}
	a.d.audit(entry)
	return approved
}

// forAgent asks the user to allow an agent's call, which a plugin relays (core
// API tools.approve). The agent is named as the client. Only a decline is
// audited here: the call's own entry records an approved one.
func (a *ApprovalService) forAgent(ctx context.Context, client, tool, badge, summary string) bool {
	caller := identity.CallerFrom(ctx)
	approved := a.d.approvals.Approve(ctx, approvals.Request{
		ID: review.NewID(), Tool: tool, Client: client, Caller: string(caller), Plugin: caller.PluginID(), Badge: badge, Summary: summary, Asked: time.Now(),
	})
	if !approved {
		a.d.audit(approvals.AuditEntry{Time: time.Now(), Client: client, Caller: string(caller), Tool: tool, Tier: badge, Result: approvals.ResultDeclined, Outcome: "declined by you", Summary: review.Abbreviate(summary)})
	}
	return approved
}
