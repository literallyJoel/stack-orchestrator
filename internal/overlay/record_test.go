package overlay

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func define(t testing.TB, root string, o config.Overlay) {
	t.Helper()
	Expect(Define(root, o.ID, func(saved *config.Overlay, _ bool) error {
		*saved = o
		return nil
	})).To(Succeed())
}

var _ = ginkgo.Describe("Overlay records", func() {
	ginkgo.It("restore steps and environment when settings are lost", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		gittest.NewRepo(t, root, "alpha")
		o := config.Overlay{ID: "login", Env: map[string]string{"FLAG": "on"}, Repos: []config.OverlayRepo{{
			Repo: "alpha", Branch: "feature/a",
			Pre: config.Steps{{Name: "build", Run: "vpr build"}},
		}}}
		define(t, root, o)

		got, err := Orphans(context.Background(), root, config.Settings{})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].FromRecord).To(BeTrue())
		Expect(got[0].Repos[0].Pre).To(HaveLen(1))
		Expect(got[0].Repos[0].Pre[0].Run).To(Equal("vpr build"))
		Expect(got[0].Env["FLAG"]).To(Equal("on"))
	})

	ginkgo.It("keep the record and settings in sync", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		define(t, root, config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}})
		Expect(Define(root, "login", func(o *config.Overlay, exists bool) error {
			if !exists {
				t.Fatal("the saved overlay was not found")
			}
			o.Repos[0].Branch = "feature/b"
			return nil
		})).To(Succeed())
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		saved, err := set.FindOverlay("login")
		Expect(err).NotTo(HaveOccurred())
		orphans, err := Orphans(ctx, root, config.Settings{})
		Expect(err).NotTo(HaveOccurred())
		Expect(orphans).To(HaveLen(1))
		Expect(orphans[0].Repos).To(HaveLen(1))
		record := orphans[0]
		Expect(saved.Repos).To(HaveLen(1))
		Expect(saved.Repos[0].Branch).To(Equal("feature/b"))
		Expect(record.Repos[0].Branch).To(Equal("feature/b"))
	})

	ginkgo.It("disappear after teardown removes the last worktree", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}, {Repo: "beta", Branch: "feature/b"}}}
		runJob(t, Provision(root, o.ID, o.Repos))
		define(t, root, o)
		runJob(t, Teardown(root, o.ID, []string{"alpha"}, workspace.RemoveClean, nil))
		if _, err := os.Stat(RecordPath(root, o.ID)); err != nil {
			ginkgo.Fail(fmt.Sprintf("the record must stay while a worktree remains: %v", err))
		}
		runJob(t, Teardown(root, o.ID, []string{"beta"}, workspace.RemoveClean, nil))
		if _, err := os.Stat(Dir(root, o.ID)); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("the record and its folder should be gone, stat err: %v", err))
		}
	})

	ginkgo.It("repair a malformed definition", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		Expect(config.UpdateSettings(root, func(settings *config.Settings) error {
			settings.PutOverlay(config.Overlay{ID: "legacy", Repos: []config.OverlayRepo{{Repo: "../old", Branch: "main"}}})
			return nil
		})).To(Succeed())
		Expect(Define(root, "legacy", func(o *config.Overlay, exists bool) error {
			if !exists || len(o.Repos) != 1 {
				t.Fatal("legacy definition was treated as a new overlay")
			}
			o.Repos[0].Repo = "old"
			return nil
		})).To(Succeed())
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		o, err := set.FindOverlay("legacy")
		Expect(err).NotTo(HaveOccurred())
		Expect(o.Repos).To(HaveLen(1))
		Expect(o.Repos[0].Repo).To(Equal("old"))
	})
})
