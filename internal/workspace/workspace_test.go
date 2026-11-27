package workspace

import (
	"context"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Workspace inventory", func() {
	ginkgo.It("excludes the main checkout from other worktrees", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		dir := gittest.NewRepo(t, root, "alpha")
		wt := filepath.Join(t.TempDir(), "feature")
		gittest.Run(t, dir, "worktree", "add", "-b", "feature/x", wt)

		got, err := OtherWorktrees(context.Background(), Repo{Name: "alpha", Path: dir})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].Branch).To(Equal("feature/x"))
	})

	ginkgo.It("returns no extras for a single checkout", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		dir := gittest.NewRepo(t, root, "alpha")
		got, err := OtherWorktrees(context.Background(), Repo{Name: "alpha", Path: dir})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(BeEmpty())
	})

	ginkgo.It("identifies the current branch", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		dir := gittest.NewRepo(t, t.TempDir(), "alpha")
		Expect(CurrentBranch(ctx, dir)).To(Equal("main"))
		Expect(CurrentBranch(ctx, t.TempDir())).To(Equal(""))
		gittest.Run(t, dir, "checkout", "-q", "--detach")
		Expect(CurrentBranch(ctx, dir)).To(Equal(""))
	})

	ginkgo.It("detects moved worktrees that need registration repair", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
		gittest.Run(t, repo, "worktree", "add", "-b", "first", first)
		gittest.Run(t, repo, "worktree", "add", "-b", "second", second)
		staging := filepath.Join(root, "in-transit")
		for _, move := range [][2]string{{first, staging}, {second, first}, {staging, second}} {
			Expect(os.Rename(move[0], move[1])).To(Succeed())
		}
		ctx := context.Background()
		Expect(RequireLinkedWorktree(ctx, repo, first)).To(HaveOccurred(), "accepted a checkout registered at its sibling's path")
		gittest.Run(t, repo, "worktree", "repair", first, second)
		Expect(RequireLinkedWorktree(ctx, repo, first)).To(Succeed())
	})
})
