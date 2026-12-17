package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Release checkouts", func() {
	ginkgo.It("keep all repositories on their original branches when a tag is missing", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.NewRepo(t, root, "beta")
		gittest.Run(t, alpha, "tag", "release")
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "prod", ServiceRepos: map[string][]string{"web": {"alpha", "beta"}}})
			return nil
		})).To(Succeed())
		stacks := pluginStacks{d: &Deps{AppDir: app}}
		_, err := stacks.Checkout(ctx, "prod", "release", func(string) {})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("beta has no commit release"))
		Expect(gittest.Run(t, alpha, "branch", "--show-current")).To(Equal("main"))
	})

	ginkgo.It("prevent rollback from retagging an active overlay", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "prod"})
			set.PutOverlay(config.Overlay{ID: "review"})
			set.ActiveStackID, set.ActiveOverlayID = "prod", "review"
			return nil
		})).To(Succeed())
		stacks := pluginStacks{d: &Deps{AppDir: app}}
		err := stacks.TagImages(ctx, "prod", map[string]string{"web": "previous"}, "", func(string) {})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("overlay review"))
	})
})
