package coreapi

import (
	"fmt"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// eventsCore is a core with the events API and three plugins: "watcher" and
// "other" may watch events, and "bare" may not.
func eventsCore(t testing.TB) (*core, *EventsAPI) {
	t.Helper()
	c := newCore(t)
	for id, caps := range map[string]string{"watcher": `["events"]`, "other": `["events"]`, "bare": `[]`} {
		plugintest.Install(t, c.plugins, `{"id": "`+id+`", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": `+caps+`}`)
	}
	events := NewEvents(New(c.jobs, c.settings, nil, nil, nil))
	events.Register(c.srv)
	return c, events
}

var _ = ginkgo.Describe("Plugin subscriptions", func() {
	ginkgo.It("deliver only watched events", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, events := eventsCore(t)
		watcher, got := c.plugin(t, "watcher")
		other, otherGot := c.plugin(t, "other")
		Expect(watcher.Call(ctx, "events.watch", nil, []string{"overlay.created"})).To(Succeed())
		Expect(other.Call(ctx, "events.watch", nil, []string{"annotations.changed"})).To(Succeed())

		events.Publish("overlay.created", OverlayCreated{ID: "fix", Caller: identity.Agent("claude-code")})
		events.Publish("annotations.changed", map[string]string{"key": "agents.createdBy"})

		wantEvent(t, next(t, got), "overlay.created", `{"id":"fix","caller":"agent:claude-code"}`)
		if e := next(t, otherGot); e.name != "annotations.changed" {
			ginkgo.Fail(fmt.Sprintf("the plugin that did not watch overlay.created got %s first", e.name))
		}
	})

	ginkgo.It("replace the watch list and stop on an empty list", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, events := eventsCore(t)
		watcher, got := c.plugin(t, "watcher")
		watch := func(names ...string) {
			t.Helper()
			Expect(watcher.Call(ctx, "events.watch", nil, names)).To(Succeed())
		}

		watch("overlay.created")
		events.Publish("overlay.created", OverlayCreated{ID: "one"})
		if e := next(t, got); e.name != "overlay.created" {
			ginkgo.Fail(fmt.Sprintf("got %s before the list was replaced", e.name))
		}

		watch("annotations.changed")
		events.Publish("overlay.created", OverlayCreated{ID: "two"})
		events.Publish("annotations.changed", nil)
		if e := next(t, got); e.name != "annotations.changed" {
			ginkgo.Fail(fmt.Sprintf("after the list was replaced, got %s", e.name))
		}

		watch()
		events.Publish("annotations.changed", nil)
		watch("overlay.created")
		events.Publish("overlay.created", OverlayCreated{ID: "three"})
		wantEvent(t, next(t, got), "overlay.created", `{"id":"three","caller":""}`)
	})

	ginkgo.It("require the events capability", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, _ := eventsCore(t)
		bare, _ := c.plugin(t, "bare")
		if err := bare.Call(ctx, "events.watch", nil, []string{"overlay.created"}); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("events.watch without the capability: %v", err))
		}
	})
})
