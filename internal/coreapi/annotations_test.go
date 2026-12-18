package coreapi

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func annotatingManifest(id, capabilities string) string {
	return fmt.Sprintf(`{"id": %q, "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"},
		"capabilities": %s,
		"annotations": {%q: {"type": "object", "properties": {"threadId": {"type": "string"}}, "required": ["threadId"]}}}`,
		id, capabilities, id+".thread")
}

// annotatingCore is a core with the overlay "feature", the plugins "t3" and
// "agents", which may annotate, and "bare", which may not.
func annotatingCore(t testing.TB) *core {
	t.Helper()
	c := newCore(t)
	plugintest.Install(t, c.plugins, annotatingManifest("t3", `["annotations"]`))
	plugintest.Install(t, c.plugins, annotatingManifest("agents", `["annotations"]`))
	plugintest.Install(t, c.plugins, annotatingManifest("bare", `[]`))
	err := overlay.Define(c.workspace, "feature", func(o *config.Overlay, _ bool) error {
		o.Repos = []config.OverlayRepo{{Repo: "api", Branch: "feature"}}
		return nil
	})
	Expect(err).NotTo(HaveOccurred())
	return c
}

func (c *core) storedAnnotations(t testing.TB) map[string]json.RawMessage {
	t.Helper()
	set, err := config.LoadSettings(c.workspace)
	Expect(err).NotTo(HaveOccurred())
	return set.Overlays[0].Annotations
}

var _ = ginkgo.Describe("Overlay annotations", func() {
	ginkgo.It("allow a plugin to annotate an overlay", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := annotatingCore(t)
		t3, _ := c.plugin(t, "t3")
		agents, _ := c.plugin(t, "agents")
		item := ItemRef{Kind: "overlay", ID: "feature"}

		var got json.RawMessage
		if err := t3.Call(ctx, "annotations.get", &got, item, "t3.thread"); err != nil || string(got) != "null" {
			ginkgo.Fail(fmt.Sprintf("before set: %s, %v", got, err))
		}
		Expect(t3.Call(ctx, "annotations.set", nil, item, "t3.thread", map[string]any{"threadId": "abc"})).To(Succeed())
		// Any plugin with the capability may read any key.
		if err := agents.Call(ctx, "annotations.get", &got, item, "t3.thread"); err != nil || string(got) != `{"threadId":"abc"}` {
			ginkgo.Fail(fmt.Sprintf("read by another plugin: %s, %v", got, err))
		}
		Expect(c.emitted).To(HaveLen(1))
		wantEvent(t, c.emitted[0], "annotations.changed", `{"item":{"kind":"overlay","id":"feature"},"key":"t3.thread","value":{"threadId":"abc"}}`)

		Expect(t3.Call(ctx, "annotations.delete", nil, item, "t3.thread")).To(Succeed())
		Expect(c.storedAnnotations(t)).To(BeEmpty())
		Expect(c.emitted).To(HaveLen(2))
		wantEvent(t, c.emitted[1], "annotations.changed", `{"item":{"kind":"overlay","id":"feature"},"key":"t3.thread","value":null}`)
	})

	ginkgo.It("validate annotations against their schemas", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := annotatingCore(t)
		t3, _ := c.plugin(t, "t3")
		item := ItemRef{Kind: "overlay", ID: "feature"}

		err := t3.Call(ctx, "annotations.set", nil, item, "t3.thread", map[string]any{"threadId": 7})
		Expect(code(err)).To(BeNumerically("==", 1))
		if got := c.storedAnnotations(t); len(got) != 0 || len(c.emitted) != 0 {
			ginkgo.Fail(fmt.Sprintf("a rejected value changed %s, sent %v", got, c.emitted))
		}
	})

	ginkgo.It("restrict plugins to their own keys", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := annotatingCore(t)
		t3, _ := c.plugin(t, "t3")
		bare, _ := c.plugin(t, "bare")
		item := ItemRef{Kind: "overlay", ID: "feature"}
		value := map[string]any{"threadId": "abc"}

		if err := t3.Call(ctx, "annotations.set", nil, item, "agents.thread", value); code(err) != 3 {
			ginkgo.Fail(fmt.Sprintf("set another plugin's key: %v", err))
		}
		if err := t3.Call(ctx, "annotations.set", nil, item, "t3.undeclared", value); code(err) != 3 {
			ginkgo.Fail(fmt.Sprintf("set an undeclared key: %v", err))
		}
		if err := t3.Call(ctx, "annotations.delete", nil, item, "agents.thread"); code(err) != 3 {
			ginkgo.Fail(fmt.Sprintf("delete another plugin's key: %v", err))
		}
		if err := bare.Call(ctx, "annotations.get", nil, item, "t3.thread"); code(err) != 3 {
			ginkgo.Fail(fmt.Sprintf("without the capability: %v", err))
		}
		if got := c.storedAnnotations(t); len(got) != 0 || len(c.emitted) != 0 {
			ginkgo.Fail(fmt.Sprintf("a refused call changed %s, sent %v", got, c.emitted))
		}
	})

	ginkgo.It("require an existing overlay", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := annotatingCore(t)
		t3, _ := c.plugin(t, "t3")
		missing := ItemRef{Kind: "overlay", ID: "gone"}

		if err := t3.Call(ctx, "annotations.get", nil, missing, "t3.thread"); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("get: %v", err))
		}
		if err := t3.Call(ctx, "annotations.set", nil, missing, "t3.thread", map[string]any{"threadId": "abc"}); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("set: %v", err))
		}
		if err := t3.Call(ctx, "annotations.delete", nil, missing, "t3.thread"); code(err) != 1 {
			ginkgo.Fail(fmt.Sprintf("delete: %v", err))
		}
		if set, _ := config.LoadSettings(c.workspace); len(set.Overlays) != 1 {
			ginkgo.Fail(fmt.Sprintf("an annotation created an overlay: %+v", set.Overlays))
		}
	})
})
