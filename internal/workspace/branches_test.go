package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// real resolves symlinks, because git reports real paths (/private/var on macOS).
func realDir(t testing.TB, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	Expect(err).NotTo(HaveOccurred())
	return r
}

func findBranch(t testing.TB, bs []Branch, name string) Branch {
	t.Helper()
	for _, b := range bs {
		if b.Name == name {
			return b
		}
	}
	ginkgo.Fail(fmt.Sprintf("branch %q not listed in %+v", name, bs))
	return Branch{}
}

var _ = ginkgo.Describe("Branch inventory", func() {
	ginkgo.It("marks local and checked-out branches", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		dir := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, dir, "branch", "feature/a")
		wt := filepath.Join(t.TempDir(), "wt")
		gittest.Run(t, dir, "worktree", "add", wt, "feature/a")

		bs, err := Branches(context.Background(), dir)
		Expect(err).NotTo(HaveOccurred())
		main := findBranch(t, bs, "main")
		Expect(main.Remote).To(BeFalse())
		Expect(main.CheckedOutIn).To(HaveLen(1))
		Expect(main.CheckedOutIn[0].Path).To(Equal(realDir(t, dir)))
		Expect(main.CheckedOutIn[0].Main).To(BeTrue())
		feature := findBranch(t, bs, "feature/a")
		Expect(feature.CheckedOutIn).To(HaveLen(1))
		Expect(feature.CheckedOutIn[0].Path).To(Equal(realDir(t, wt)))
		Expect(feature.CheckedOutIn[0].Main).To(BeFalse())
	})

	ginkgo.It("marks origin-only branches as remote", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		dir := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, dir, "update-ref", "refs/remotes/origin/only-remote", "HEAD")

		bs, err := Branches(context.Background(), dir)
		Expect(err).NotTo(HaveOccurred())
		Expect(findBranch(t, bs, "only-remote").Remote).To(BeTrue())
	})

	ginkgo.It("flags and prunes missing worktrees", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		dir := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, dir, "branch", "feature/gone")
		wt := filepath.Join(t.TempDir(), "wt")
		gittest.Run(t, dir, "worktree", "add", wt, "feature/gone")
		Expect(os.RemoveAll(wt)).To(Succeed())
		ctx := context.Background()

		bs, err := Branches(ctx, dir)
		Expect(err).NotTo(HaveOccurred())
		gone := findBranch(t, bs, "feature/gone")
		Expect(gone.CheckedOutIn).To(HaveLen(1))
		Expect(gone.CheckedOutIn[0].Missing).To(BeTrue())

		Expect(PruneWorktrees(dir)(ctx, func(string) {})).To(Succeed())
		bs, err = Branches(ctx, dir)
		Expect(err).NotTo(HaveOccurred())
		gone = findBranch(t, bs, "feature/gone")
		Expect(gone.CheckedOutIn).To(BeEmpty())
		main := findBranch(t, bs, "main")
		Expect(main.CheckedOutIn).To(HaveLen(1))
	})
})
