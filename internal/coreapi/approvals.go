package coreapi

import (
	"context"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// RegisterApprovals serves approvals.request on srv. request asks the user and
// returns their answer; a request that is cancelled or times out is declined.
func RegisterApprovals(srv *rpc.Server, request func(ctx context.Context, action, badge, summary string) bool) {
	srv.Handle("approvals.request", func(ctx context.Context, action, badge, summary string) (bool, error) {
		if action == "" {
			return false, fmt.Errorf("an approval request needs an action name")
		}
		if badge != "reversible" && badge != "interrupting" {
			return false, fmt.Errorf("badge must be reversible or interrupting, not %q", badge)
		}
		return request(ctx, action, badge, summary), nil
	})
}
