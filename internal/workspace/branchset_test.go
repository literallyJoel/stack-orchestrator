package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Branch sets", func() {
	ginkgo.It("branch from each repository’s default without switching", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		root := t.TempDir()
		a := Repo{Name: "a", Path: gittest.NewRepo(t, root, "a")}
		b := Repo{Name: "b", Path: gittest.NewRepo(t, root, "b")}
		gittest.Run(t, b.Path, "switch", "-q", "-c", "elsewhere")
		gittest.Commit(t, b.Path, "other", "x")

		set, err := PlanBranchSet(ctx, "feature/x", []BranchStart{{Repo: a}, {Repo: b}})
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Create(ctx, func(string) {})).To(Succeed())
		for _, r := range []Repo{a, b} {
			if got, want := gittest.Run(t, r.Path, "rev-parse", "feature/x"), gittest.Run(t, r.Path, "rev-parse", "main"); got != want {
				ginkgo.Fail(fmt.Sprintf("%s: feature/x is at %s, not at main %s", r.Name, got, want))
			}
			Expect(gittest.Run(t, r.Path, "for-each-ref", "--format=%(upstream)", "refs/heads/feature/x")).To(Equal(""))
		}
		Expect(gittest.Run(t, b.Path, "branch", "--show-current")).To(Equal("elsewhere"))
		Expect(PlanBranchSet(ctx, "feature/x", []BranchStart{{Repo: a}})).Error().To(MatchError(ContainSubstring("already has")))
	})

	ginkgo.It("leave every repository untouched if one fails", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		root := t.TempDir()
		a := Repo{Name: "a", Path: gittest.NewRepo(t, root, "a")}
		b := Repo{Name: "b", Path: gittest.NewRepo(t, root, "b")}
		set, err := PlanBranchSet(ctx, "x", []BranchStart{{Repo: a}, {Repo: b}})
		Expect(err).NotTo(HaveOccurred())
		// Another git process holding the ref's lock makes b's branch fail.
		Expect(os.WriteFile(filepath.Join(b.Path, ".git", "refs", "heads", "x.lock"), nil, 0o600)).To(Succeed())

		Expect(set.Create(ctx, func(string) {})).To(HaveOccurred(), "the failure in b should be reported")
		Expect(refExists(ctx, a.Path, "refs/heads/x")).To(BeFalse(), "the branch made in a should have been removed again")
	})

	ginkgo.It("protect branches from unsafe deletion", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		root := t.TempDir()
		origin := gittest.NewRepo(t, root, "origin")
		gittest.Run(t, root, "clone", "-q", origin, "clone")
		repo := filepath.Join(root, "clone")
		gittest.Run(t, repo, "branch", "held")
		gittest.Run(t, repo, "worktree", "add", "-q", filepath.Join(root, "wt"), "held")
		gittest.Run(t, repo, "switch", "-q", "-c", "unpushed")
		gittest.Commit(t, repo, "new", "x")
		gittest.Run(t, repo, "switch", "-q", "-c", "pushed", "main")
		gittest.Run(t, repo, "switch", "-q", "main")

		for _, c := range []struct {
			branch    string
			confirmed bool
			refused   string
		}{
			{"main", true, "checked out"},
			{"held", true, "checked out"},
			{"unpushed", false, "1 unpushed"},
			{"unpushed", true, ""},
			{"pushed", false, ""},
			{"absent", true, "no local branch"},
		} {
			_, err := PlanBranchDeletion(ctx, repo, c.branch, "", c.confirmed)
			if c.refused == "" && err != nil || c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)) {
				ginkgo.Fail(fmt.Sprintf("%s (confirmed %v): got %v, want refusal %q", c.branch, c.confirmed, err, c.refused))
			}
		}
		plan, err := PlanBranchDeletion(ctx, repo, "unpushed", "", true)
		Expect(err).NotTo(HaveOccurred())
		Expect(plan.Delete(ctx)).To(Succeed())
		Expect(refExists(ctx, repo, "refs/heads/unpushed")).To(BeFalse(), "the branch is still there")
	})

	ginkgo.It("recheck local tips after preflight", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "api")
		gittest.Run(t, repo, "branch", "done")
		gittest.Commit(t, repo, "later", "next")
		gittest.Run(t, repo, "update-ref", "refs/remotes/origin/done", "HEAD")
		branches, err := Branches(ctx, repo)
		Expect(err).NotTo(HaveOccurred())
		tip := findBranch(t, branches, "done").Tip
		Expect(tip).To(Equal(gittest.Run(t, repo, "rev-parse", "done")))
		plan, err := PlanBranchDeletion(ctx, repo, "done", tip, true)
		Expect(err).NotTo(HaveOccurred())
		gittest.Run(t, repo, "branch", "-f", "done", "HEAD")
		if err := plan.Delete(ctx); err == nil || !strings.Contains(err.Error(), "changed") {
			ginkgo.Fail(fmt.Sprintf("expected a refusal, got %v", err))
		}
		Expect(gittest.Run(t, repo, "rev-parse", "done")).To(Equal(gittest.Run(t, repo, "rev-parse", "HEAD")), "lost the new tip")
	})
})
