package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// worktreeOnBranch is a repo whose feature branch, checked out in a worktree,
// changes file, while main has moved on and changes mainFile.
func worktreeOnBranch(t testing.TB, file, mainFile string) (repo, wt string) {
	t.Helper()
	root := t.TempDir()
	repo = gittest.NewRepo(t, root, "repo")
	wt = filepath.Join(root, "wt")
	gittest.Run(t, repo, "worktree", "add", "-q", "-b", "feature", wt)
	gittest.Commit(t, wt, file, "feature\n")
	gittest.Commit(t, repo, mainFile, "main\n")
	return repo, wt
}

// clones returns a bare origin and two clones of it.
func clones(t testing.TB) (origin, a, b string) {
	t.Helper()
	root := t.TempDir()
	seed := gittest.NewRepo(t, root, "seed")
	origin = filepath.Join(root, "origin.git")
	gittest.Run(t, root, "clone", "-q", "--bare", seed, origin)
	a, b = filepath.Join(root, "a"), filepath.Join(root, "b")
	gittest.Run(t, root, "clone", "-q", origin, a)
	gittest.Run(t, root, "clone", "-q", origin, b)
	return origin, a, b
}

var _ = ginkgo.Describe("Branch synchronisation", func() {
	ginkgo.It("rebases a branch onto its base", func() {
		t := ginkgo.GinkgoTB()
		gittest.Identity(t)
		repo, wt := worktreeOnBranch(t, "feature-file", "main-file")

		Expect(Sync(context.Background(), wt, "refs/heads/main", Rebase, func(string) {})).To(Succeed())
		Expect(gittest.Run(t, wt, "rev-parse", "HEAD~1")).To(Equal(gittest.Run(t, repo, "rev-parse", "main")), "the branch's commit should now sit on main")
	})

	ginkgo.It("undoes an interrupted rebase", func() {
		t := ginkgo.GinkgoTB()
		gittest.Identity(t)
		_, wt := worktreeOnBranch(t, "README", "README")
		before := gittest.Run(t, wt, "rev-parse", "HEAD")

		Expect(Sync(context.Background(), wt, "refs/heads/main", Rebase, func(string) {})).To(HaveOccurred(), "a conflicting rebase should fail")
		Expect(gittest.Run(t, wt, "rev-parse", "HEAD")).To(Equal(before))
		Expect(gittest.Run(t, wt, "status", "--porcelain")).To(Equal(""))
	})

	ginkgo.It("checks the matching branch and rejects changes after review", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		gittest.Identity(t)
		origin, a, _ := clones(t)
		before := gittest.Run(t, a, "rev-parse", "HEAD")
		gittest.Run(t, a, "push", "-q", "origin", "HEAD:refs/heads/feature")
		tip := gittest.Commit(t, a, "base", "upstream")
		gittest.Run(t, a, "push", "-q", "origin", "HEAD:refs/heads/main")
		gittest.Run(t, a, "switch", "-q", "-c", "feature")
		want := PushStatus{Branch: "feature", Tip: tip, Ahead: 1, Unpushed: 0}
		Expect(InspectPush(ctx, a)).To(Equal(want))

		push := Push(a, "feature", tip, true)
		gittest.Commit(t, a, "private", "still editing")
		Expect(push(ctx, func(string) {})).To(HaveOccurred(), "the queued push accepted a different commit")
		Expect(gittest.Run(t, origin, "rev-parse", "feature")).To(Equal(before))
	})

	ginkgo.It("replaces only the remote tip reviewed locally", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		gittest.Identity(t)
		origin, a, b := clones(t)
		push := func(lease bool) error { return Push(a, "feature", "", lease)(ctx, func(string) {}) }
		gittest.Run(t, a, "switch", "-q", "-c", "feature")
		gittest.Commit(t, a, "f", "1")
		Expect(push(false)).To(Succeed())
		Expect(gittest.Run(t, a, "rev-parse", "--abbrev-ref", "feature@{upstream}")).To(Equal("origin/feature"))

		gittest.Run(t, a, "commit", "-q", "--amend", "-m", "rewritten")
		Expect(push(false)).To(HaveOccurred(), "a rewritten branch should need the lease")
		Expect(push(true)).To(Succeed())

		gittest.Run(t, b, "fetch", "-q")
		gittest.Run(t, b, "switch", "-q", "feature")
		theirs := gittest.Commit(t, b, "g", "theirs")
		gittest.Run(t, b, "push", "-q")
		gittest.Run(t, a, "commit", "-q", "--amend", "-m", "rewritten again")
		gittest.Run(t, a, "fetch", "-q") // as the app's auto-fetch would
		if err := push(true); err == nil || !strings.Contains(err.Error(), "origin/feature") {
			ginkgo.Fail(fmt.Sprintf("expected a refusal naming the remote branch to review, got %v", err))
		}
		Expect(gittest.Run(t, origin, "rev-parse", "feature")).To(Equal(theirs), "the other push was lost")
	})

	ginkgo.It("fetches a pull request head into a local branch", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		_, a, b := clones(t)
		gittest.Run(t, b, "switch", "-q", "-c", "fork-work")
		head := gittest.Commit(t, b, "f", "x")
		gittest.Run(t, b, "push", "-q", "origin", "HEAD:refs/pull/7/head")

		Expect(FetchPullRequest(a, 7)(ctx, func(string) {})).To(Succeed())
		Expect(gittest.Run(t, a, "rev-parse", "refs/heads/pr/7")).To(Equal(head))

		next := gittest.Commit(t, b, "f", "more work")
		gittest.Run(t, b, "push", "-q", "origin", "HEAD:refs/pull/7/head")
		Expect(FetchPullRequest(a, 7)(ctx, func(string) {})).To(Succeed())
		Expect(gittest.Run(t, a, "rev-parse", "pr/7")).To(Equal(next))

		gittest.Run(t, a, "switch", "pr/7")
		local := gittest.Commit(t, a, "notes", "unpublished edits")
		gittest.Run(t, a, "switch", "main")
		Expect(FetchPullRequest(a, 7)(ctx, func(string) {})).To(HaveOccurred(), "a new review must not overwrite local commits")
		Expect(gittest.Run(t, a, "rev-parse", "pr/7")).To(Equal(local))
	})
})
