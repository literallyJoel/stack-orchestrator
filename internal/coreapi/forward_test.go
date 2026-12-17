package coreapi

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// forwardingCore is a core whose forwarded calls record who made them, with
// the plugin "web", which may forward calls, and "bare", which may not.
func forwardingCore(t testing.TB) (c *core, callers *[]identity.Caller, forward *ForwardAPI) {
	t.Helper()
	c = newCore(t)
	for id, caps := range map[string]string{"web": `["forwardCalls"]`, "bare": `[]`} {
		plugintest.Install(t, c.plugins, `{"id": "`+id+`", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": `+caps+`}`)
	}
	callers = new([]identity.Caller)
	api := New(c.jobs, c.settings, nil, nil, nil)
	forward = NewForward(api, func(ctx context.Context, _, method string, args []json.RawMessage) (json.RawMessage, error) {
		*callers = append(*callers, identity.CallerFrom(ctx))
		return json.RawMessage(`"done"`), nil
	})
	forward.Register(c.srv)
	return c, callers, forward
}

var _ = ginkgo.Describe("Request forwarding", func() {
	ginkgo.It("carries the web user’s identity", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, callers, _ := forwardingCore(t)
		p, _ := c.plugin(t, "web")

		var result string
		if err := p.Call(ctx, "forward.call", &result, "ana@example.com", "StackService.Up", []string{}); err != nil || result != "done" {
			ginkgo.Fail(fmt.Sprintf("got %q, %v", result, err))
		}
		Expect(*callers).To(HaveLen(1))
		Expect((*callers)[0]).To(Equal(identity.Web("ana@example.com")))
		if err := p.Call(ctx, "forward.call", nil, "", "StackService.Up", []string{}); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("a call for no user: %v", err))
		}
	})

	ginkgo.It("prevents impersonation without forwarding permission", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, callers, _ := forwardingCore(t)
		p, _ := c.plugin(t, "bare")

		if err := p.Call(ctx, "forward.call", nil, "ana@example.com", "StackService.Up", []string{}); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("forward.call: %v", err))
		}
		if err := p.Call(ctx, "forward.watch", nil, true); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("forward.watch: %v", err))
		}
		Expect(*callers).To(BeEmpty())
	})

	ginkgo.It("delivers the same events to a subscriber as to the app", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, _, forward := forwardingCore(t)
		p, events := c.plugin(t, "web")
		Expect(p.Call(ctx, "forward.watch", nil, true)).To(Succeed())

		forward.Publish("jobs.changed", map[string]int{"n": 1})
		wantEvent(t, next(t, events), "forward.event", `{"name":"jobs.changed","data":{"n":1}}`)

		Expect(p.Call(ctx, "forward.watch", nil, false)).To(Succeed())
		forward.Publish("jobs.changed", 2)
		Expect(p.Call(ctx, "forward.watch", nil, true)).To(Succeed())
		// The stream preserves order. A leaked event would arrive before this one.
		forward.Publish("jobs.changed", 3)
		wantEvent(t, next(t, events), "forward.event", `{"name":"jobs.changed","data":3}`)
	})
})
