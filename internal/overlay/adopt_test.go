package overlay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Overlay adoption", func() {
	ginkgo.It("finds worktrees without a definition", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.NewRepo(t, root, "beta")
		gittest.Run(t, alpha, "branch", "feature/login")
		wt := WorktreePath(root, "login", "alpha")
		Expect(os.MkdirAll(filepath.Dir(wt), 0o755)).To(Succeed())
		gittest.Run(t, alpha, "worktree", "add", wt, "feature/login")
		ctx := context.Background()

		got, err := Orphans(ctx, root, config.Settings{})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].ID).To(Equal("login"))
		Expect(got[0].Repos).To(HaveLen(1))
		Expect(got[0].Repos[0].Repo).To(Equal("alpha"))
		Expect(got[0].Repos[0].Branch).To(Equal("feature/login"))

		set := config.Settings{Overlays: []config.Overlay{{ID: "login"}}}
		if got, err := Orphans(ctx, root, set); err != nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("known overlay: orphans %v, error %v", got, err))
		}
	})

	ginkgo.It("rejects an unrelated checkout", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "review", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "topic"}}}
		gittest.NewRepo(t, Dir(root, o.ID), "alpha")
		ctx := context.Background()
		got, err := Orphans(ctx, root, config.Settings{})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].Repos).To(BeEmpty())
		Expect(got[0].Skipped).To(HaveLen(1))
		st := Status(ctx, root, o)
		Expect(st).To(HaveLen(1))
		Expect(st[0].Error).NotTo(BeEmpty())
		Expect(st[0].Exists).To(BeFalse())
		Expect(st[0].Preview).To(BeNil())
		stack := config.Stack{ComposeFiles: []string{filepath.Join(root, "alpha", "compose.yaml")}, ComposeHook: "touch hook-ran"}
		Expect(Running(ctx, root, stack, o)).Error().To(HaveOccurred(), "running used the foreign checkout")
		if _, err := os.Stat(filepath.Join(Dir(root, o.ID), "alpha", "hook-ran")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("Compose hook ran inside the foreign checkout: %v", err))
		}
		preview, err := Describe(ctx, root, config.Stack{ComposeFiles: []string{filepath.Join(root, "alpha", "compose.yaml")}}, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos).To(HaveLen(1))
		Expect(preview.Repos[0].Exists).To(BeFalse())
		Expect(strings.Join(preview.Warnings, "\n")).To(ContainSubstring("linked worktree"))
	})
})
