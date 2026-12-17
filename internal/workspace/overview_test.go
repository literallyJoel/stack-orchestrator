package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Repository overview", func() {
	ginkgo.It("reads the repository and each checkout", func() {
		t := ginkgo.GinkgoTB()
		gittest.Identity(t)
		root := t.TempDir()
		origin := gittest.NewRepo(t, root, "origin")
		gittest.Run(t, root, "clone", "-q", origin, "clone")
		repo := filepath.Join(root, "clone")
		gittest.Run(t, repo, "branch", "gone")
		gittest.Run(t, repo, "push", "-q", "-u", "origin", "gone")
		gittest.Run(t, origin, "branch", "-q", "-D", "gone")
		gittest.Run(t, repo, "fetch", "-q", "--prune")
		gittest.Run(t, repo, "worktree", "add", "-q", filepath.Join(root, "wt"), "gone")
		gittest.Run(t, repo, "worktree", "add", "-q", "--detach", filepath.Join(root, "lost"))
		Expect(os.RemoveAll(filepath.Join(root, "lost"))).To(Succeed())
		gittest.Write(t, repo, "README", "stashed\n")
		gittest.Run(t, repo, "stash", "-q")
		gittest.Commit(t, repo, "local", "x")
		gittest.Write(t, repo, "dirty", "x")

		o := OverviewAll(context.Background(), []Repo{{Name: "clone", Path: repo}})[0]
		Expect(o.Error).To(Equal(""))
		Expect(o.DefaultBranch).To(Equal("main"))
		Expect(o.Origin).To(Equal(origin))
		Expect(o.FetchedAt).NotTo(BeNumerically("==", 0))
		Expect(o.Stashes).To(BeNumerically("==", 1))
		Expect(o.Checkouts).To(HaveLen(3))
		main := o.Checkouts[0]
		Expect(main.Main).To(BeTrue())
		Expect(main.Branch).To(Equal("main"))
		Expect(main.Ahead).To(BeNumerically("==", 1))
		Expect(main.Changed).To(BeNumerically("==", 1))
		Expect(main.UpstreamGone).To(BeFalse())
		Expect(main.LastCommit).NotTo(BeNil())
		Expect(main.LastCommit.Subject).To(Equal("change local"))
		// Git lists worktrees after the main checkout by path.
		if lost := o.Checkouts[1]; !lost.Missing || lost.LastCommit != nil || lost.Error != "" {
			ginkgo.Fail(fmt.Sprintf("a missing worktree should be listed without its state: %+v", lost))
		}
		if wt := o.Checkouts[2]; wt.Main || wt.Branch != "gone" || !wt.UpstreamGone {
			ginkgo.Fail(fmt.Sprintf("worktree: %+v", wt))
		}
	})

	ginkgo.It("recognises locked worktrees on offline drives", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "api")
		portable := filepath.Join(root, "portable")
		gittest.Run(t, repo, "worktree", "add", "-q", "-b", "held", portable)
		gittest.Run(t, repo, "worktree", "lock", "--reason", "offline drive", portable)
		Expect(os.Rename(portable, filepath.Join(root, "offline"))).To(Succeed())
		o := Overview(ctx, Repo{Path: repo})
		Expect(o.Checkouts).To(HaveLen(2))
		Expect(o.Checkouts[1].Missing).To(BeTrue())
		Expect(o.Checkouts[1].Locked).To(BeTrue())
	})
})
