package coreapi

import (
	"fmt"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func pluginManifest(id, capabilities string) string {
	return fmt.Sprintf(`{"id": %q, "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"},
		"capabilities": %s,
		"settings": {"type": "object", "properties": {
			"retries": {"type": "integer", "minimum": 0},
			"token": {"type": "string", "writeOnly": true}}}}`, id, capabilities)
}

// keychainCore is a core whose keychain is a private folder, with the plugins
// "demo" and "other", which may use secrets, and "bare", which may not.
func keychainCore(t testing.TB) *core {
	t.Helper()
	plugintest.PrivateKeychain(t)
	c := newCore(t)
	plugintest.Install(t, c.plugins, pluginManifest("demo", `["secrets"]`))
	plugintest.Install(t, c.plugins, pluginManifest("other", `["secrets"]`))
	plugintest.Install(t, c.plugins, pluginManifest("bare", `[]`))
	return c
}

var _ = ginkgo.Describe("Plugin settings API", func() {
	ginkgo.It("updates a plugin’s own settings", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := keychainCore(t)
		demo, _ := c.plugin(t, "demo")

		Expect(demo.Call(ctx, "settings.set", nil, map[string]any{"retries": 3, "token": "s3cret"})).To(Succeed())
		got, err := c.settings.Get("demo")
		Expect(err).NotTo(HaveOccurred())
		Expect(got["retries"]).To(BeNumerically("==", 3.0))
		Expect(fmt.Sprint(got["token"])).To(Equal("[hidden]"))
		if other, _ := c.settings.Get("other"); other["retries"] != nil {
			ginkgo.Fail(fmt.Sprintf("another plugin's settings = %v", other))
		}

		err = demo.Call(ctx, "settings.set", nil, map[string]any{"retries": "often"})
		Expect(code(err)).To(BeNumerically("==", 1))
		Expect(err.Error()).To(ContainSubstring("/retries"))
	})

	ginkgo.It("isolates secrets by plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := keychainCore(t)
		demo, _ := c.plugin(t, "demo")
		other, _ := c.plugin(t, "other")

		Expect(demo.Call(ctx, "secrets.set", nil, "session", "abc123")).To(Succeed())
		var got *string
		if err := demo.Call(ctx, "secrets.get", &got, "session"); err != nil || got == nil || *got != "abc123" {
			ginkgo.Fail(fmt.Sprintf("get = %v, %v", got, err))
		}
		got = nil
		if err := other.Call(ctx, "secrets.get", &got, "session"); err != nil || got != nil {
			ginkgo.Fail(fmt.Sprintf("another plugin read %v, %v", got, err))
		}

		// A setting's secret is kept beside the plugin's own, out of its reach.
		Expect(demo.Call(ctx, "settings.set", nil, map[string]any{"token": "from-settings"})).To(Succeed())
		if err := demo.Call(ctx, "secrets.get", &got, "token"); err != nil || got != nil {
			ginkgo.Fail(fmt.Sprintf("read a setting as a secret: %v, %v", got, err))
		}
		Expect(demo.Call(ctx, "secrets.get", &got, "setting:token")).To(HaveOccurred(), "reached the setting's keychain account")

		Expect(demo.Call(ctx, "secrets.delete", nil, "session")).To(Succeed())
		Expect(demo.Call(ctx, "secrets.delete", nil, "session")).To(Succeed())
		got = new("x")
		if err := demo.Call(ctx, "secrets.get", &got, "session"); err != nil || got != nil {
			ginkgo.Fail(fmt.Sprintf("after delete: %v, %v", got, err))
		}
	})

	ginkgo.It("requires the secrets capability", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := keychainCore(t)
		bare, _ := c.plugin(t, "bare")
		err := bare.Call(ctx, "secrets.set", nil, "session", "abc123")
		if e, ok := err.(*rpc.Error); !ok || e.Code != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("error = %v", err))
		}
	})
})
