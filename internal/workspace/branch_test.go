package workspace

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Branch landing", func() {
	ginkgo.It("creates a branch without checking it out", func() {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "repo")
		Expect(CreateBranch(context.Background(), repo, "feature/x", "")).To(Succeed())
		Expect(gittest.Run(t, repo, "branch", "--show-current")).To(Equal("main"))
		Expect(gittest.Run(t, repo, "rev-parse", "feature/x")).To(Equal(gittest.Run(t, repo, "rev-parse", "main")))
		Expect(CreateBranch(context.Background(), repo, "bad name..", "")).To(HaveOccurred(), "an invalid name was accepted")
	})

	ginkgo.It("reports merged and deleted upstreams", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		root := t.TempDir()
		origin := gittest.NewRepo(t, root, "origin")
		gittest.Run(t, root, "clone", "-q", origin, "clone")
		repo := root + "/clone"
		commit := func(branch, file string) {
			t.Helper()
			gittest.Run(t, repo, "switch", "-q", "-c", branch, "origin/main")
			gittest.Write(t, repo, file, file)
			gittest.Run(t, repo, "add", file)
			gittest.Run(t, repo, "commit", "-q", "-m", file)
			gittest.Run(t, repo, "push", "-q", "-u", "origin", branch)
		}
		commit("merged", "a")
		commit("open", "b")
		commit("deleted", "c")
		gittest.Run(t, repo, "switch", "-q", "-c", "local", "origin/main")
		gittest.Run(t, repo, "switch", "-q", "main")
		gittest.Run(t, origin, "merge", "-q", "merged")
		gittest.Run(t, origin, "branch", "-q", "-D", "deleted")
		gittest.Run(t, repo, "fetch", "-q", "--prune", "origin")

		for branch, want := range map[string]Landing{
			"merged":  {Merged: true},
			"open":    {},
			"deleted": {UpstreamGone: true},
			"local":   {},
			"main":    {},
		} {
			Expect(BranchLanding(ctx, repo, branch)).To(Equal(want))
		}
	})
})
