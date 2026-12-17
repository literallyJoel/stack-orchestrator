package approvals

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

// ApprovalTimeout is how long an interrupting call waits for the user. After it,
// the call is declined, so an agent is never left waiting forever.
const ApprovalTimeout = 10 * time.Minute

// Events sent to the apps while a request waits and when it ends.
const (
	RequestedEvent = "approval.requested"
	ClosedEvent    = "approval.closed"
)

// Request asks the user to allow one action: an agent's tool call or a
// plugin's own action.
type Request struct {
	ID string `json:"id"`
	// Tool is the tool's or action's name.
	Tool   string `json:"tool"`
	Client string `json:"client"`
	// Caller is who passed the request to the core (identity.Caller), empty for
	// an agent's call straight to the MCP server.
	Caller string `json:"caller,omitempty"`
	// Plugin is the plugin that offers the tool or asked, empty for a core tool.
	Plugin string `json:"plugin,omitempty"`
	// Badge is the tool's tier: "reversible" or "interrupting".
	Badge   string    `json:"badge"`
	Summary string    `json:"summary"`
	Asked   time.Time `json:"asked"`
}

// NewID returns a random ID for a request or a session.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

type Closed struct {
	ID string `json:"id"`
}

// Broker holds requests until a client answers or the call ends.
type Broker struct {
	Emit    func(event string, data any)
	Timeout time.Duration

	mu      sync.Mutex
	pending map[string]pendingApproval
}

type pendingApproval struct {
	req    Request
	answer chan bool
}

// Approve asks the user and waits for the answer. Cancelling ctx declines.
func (b *Broker) Approve(ctx context.Context, req Request) bool {
	ch := make(chan bool, 1)
	b.mu.Lock()
	if b.pending == nil {
		b.pending = map[string]pendingApproval{}
	}
	if _, exists := b.pending[req.ID]; exists {
		b.mu.Unlock()
		return false
	}
	b.pending[req.ID] = pendingApproval{req: req, answer: ch}
	b.mu.Unlock()
	if b.Emit != nil {
		b.Emit(RequestedEvent, req)
	}

	timeout := b.Timeout
	if timeout == 0 {
		timeout = ApprovalTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var approved bool
	select {
	case approved = <-ch:
	case <-ctx.Done():
		b.resolve(req.ID, false)
		approved = <-ch
	}
	if b.Emit != nil {
		b.Emit(ClosedEvent, Closed{ID: req.ID})
	}
	return approved
}

func (b *Broker) resolve(id string, approve bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.pending[id]
	if ok {
		delete(b.pending, id)
		p.answer <- approve
	}
	return ok
}

func (b *Broker) Decide(id string, approve bool) error {
	if !b.resolve(id, approve) {
		return errors.New("that request has already been answered or has timed out")
	}
	return nil
}

// Invalidate withdraws requests that were presented for a previous workspace or stack.
func (b *Broker) Invalidate() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, p := range b.pending {
		delete(b.pending, id)
		p.answer <- false
	}
}

func (b *Broker) Pending() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Request, 0, len(b.pending))
	for _, p := range b.pending {
		out = append(out, p.req)
	}
	return out
}
