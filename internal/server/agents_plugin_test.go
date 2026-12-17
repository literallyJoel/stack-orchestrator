package server

import (
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// creator returns the raw agents.createdBy annotation of an overlay, or "".
func creator(t testing.TB, root, id string) string {
	t.Helper()
	set, err := config.LoadSettings(root)
	Expect(err).NotTo(HaveOccurred())
	o, err := set.FindOverlay(id)
	Expect(err).NotTo(HaveOccurred())
	return string(o.Annotations["agents.createdBy"])
}

func waitUntil(what string, cond func() bool) {
	ginkgo.GinkgoHelper()
	Eventually(cond, 10*time.Second, 20*time.Millisecond).Should(BeTrue(), "waiting for %s", what)
}

var _ = ginkgo.Describe("Overlay attribution", func() {
	// This spec runs the real agents plugin on the server and checks that an
	// overlay an agent creates through MCP names the agent, and one the app
	// creates does not.
	ginkgo.It("records the creating agent through the Agents plugin", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		appDir, root := shortDir(t), t.TempDir()
		Expect(config.WriteWorkspace(appDir, root)).To(Succeed())
		gittest.NewRepo(t, root, "alpha")
		s := New(appDir, func() {})
		ginkgo.DeferCleanup(s.plugins.Stop)
		ps := &PluginService{d: s.Deps, store: store.Open(appDir), host: s.plugins, settings: s.pluginSettings}
		installBuiltPluginOn(t, ps, "agents")

		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "mine"}}
		Expect((&OverlayService{d: s.Deps}).Save("mine", "Mine", repos, nil)).Error().NotTo(HaveOccurred())
		ctx := identity.WithCaller(specCtx, identity.Agent("claude-code"))
		args := map[string]any{"id": "fix", "repos": []any{map[string]any{"repo": "alpha", "branch": "fix/a"}}}
		Expect(callToolAs[any](t, ctx, s.tools, "overlay_create", args)).Error().NotTo(HaveOccurred())

		// The plugin hears of overlays in the order they were made, so once the
		// agent's overlay is named, the app's has been heard too and must stay unnamed.
		waitUntil("the agent's overlay to be named", func() bool {
			return creator(t, root, "fix") == `"claude-code"`
		})
		Expect(creator(t, root, "mine")).To(Equal(""))
	})
})
