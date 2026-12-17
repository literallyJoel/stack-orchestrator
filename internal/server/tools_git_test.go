package server

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// gitWorkspace is a workspace with repos a and b, and an overlay, ov, whose
// worktrees have each repo's feature branch checked out.
func gitWorkspace(t testing.TB) (root string, tools *agentTools) {
	t.Helper()
	gittest.Identity(t)
	root, app := t.TempDir(), t.TempDir()
	for _, name := range []string{"a", "b"} {
		repo := gittest.NewRepo(t, root, name)
		gittest.Run(t, repo, "worktree", "add", "-q", "-b", "feature", overlay.WorktreePath(root, "ov", name))
	}
	Expect(config.WriteWorkspace(app, root)).To(Succeed())
	Expect(config.UpdateSettings(root, func(set *config.Settings) error {
		set.PutOverlay(config.Overlay{ID: "ov", Repos: []config.OverlayRepo{{Repo: "a", Branch: "feature"}, {Repo: "b", Branch: "feature"}}})
		return nil
	})).To(Succeed())
	return root, newAgentTools(&Deps{AppDir: app, Jobs: jobs.NewManager(nil)}, nil)
}

// runTool calls a tool that starts a job and waits for the job.
func runTool(t testing.TB, tools *agentTools, name string, args map[string]any) (jobs.Info, error) {
	t.Helper()
	started, err := callTool[startedJob](t, tools, name, args)
	if err != nil {
		return jobs.Info{}, err
	}
	return tools.d.Jobs.Wait(context.Background(), started.Job.ID)
}

var _ = ginkgo.Describe("Repository tools", func() {
	ginkgo.It("report the checked-out branch after a manual switch", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		path := overlay.WorktreePath(root, "ov", "a")
		gittest.Run(t, path, "switch", "-c", "other")
		tip := gittest.Commit(t, path, "private", "unpublished")
		for _, wantBranch := range []string{"other", ""} {
			if wantBranch == "" {
				gittest.Run(t, path, "switch", "--detach")
			}
			result, err := callTool[struct {
				Repos []unpushedRepo `json:"repos"`
			}](t, tools, "overlay_unpushed", map[string]any{"id": "ov"})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Repos).To(HaveLen(2))
			Expect(result.Repos[0]).To(Equal((unpushedRepo{"a", workspace.PushStatus{Branch: wantBranch, Tip: tip, Unpushed: 2, Ahead: 2}})))
		}
	})

	ginkgo.It("leave every repository intact on a predicted conflict", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		a, b := workspace.RepoPath(root, "a"), workspace.RepoPath(root, "b")
		gittest.Commit(t, overlay.WorktreePath(root, "ov", "a"), "feature-file", "x")
		gittest.Commit(t, a, "main-file", "x")
		gittest.Commit(t, overlay.WorktreePath(root, "ov", "b"), "README", "feature\n")
		gittest.Commit(t, b, "README", "main\n")
		before := gittest.Run(t, a, "rev-parse", "feature")

		_, err := runTool(t, tools, "overlay_sync", map[string]any{"id": "ov"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("b (README)"))
		Expect(gittest.Run(t, a, "rev-parse", "feature")).To(Equal(before), "a was changed although b would conflict")

		gittest.Run(t, b, "reset", "-q", "--hard", "HEAD~1")
		info, err := runTool(t, tools, "overlay_sync", map[string]any{"id": "ov"})
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Status).To(Equal(jobs.Succeeded))
		Expect(gittest.Run(t, a, "rev-parse", "feature~1")).To(Equal(gittest.Run(t, a, "rev-parse", "main")), "a's feature branch should have been rebased onto main")
	})

	ginkgo.It("preserve up-to-date merges during sync", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		a, b := workspace.RepoPath(root, "a"), workspace.RepoPath(root, "b")
		wt := overlay.WorktreePath(root, "ov", "b")
		base := gittest.Commit(t, a, "new-base", "a")
		gittest.Commit(t, wt, "feature", "b")
		gittest.Commit(t, b, "new-base", "b")
		gittest.Run(t, wt, "merge", "--no-edit", "main")
		merged := gittest.Run(t, wt, "rev-parse", "HEAD")

		info, err := runTool(t, tools, "overlay_sync", map[string]any{"id": "ov", "strategy": "rebase"})
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Status).To(Equal(jobs.Succeeded))
		Expect(gittest.Run(t, a, "rev-parse", "feature")).To(Equal(base))
		Expect(gittest.Run(t, wt, "rev-parse", "HEAD")).To(Equal(merged))
		info, err = runTool(t, tools, "overlay_sync", map[string]any{"id": "ov", "strategy": "rebase"})
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Status).To(Equal(jobs.Succeeded))
		Expect(gittest.Run(t, wt, "rev-parse", "HEAD")).To(Equal(merged))
	})

	ginkgo.It("cancel a whole deletion batch for a protected branch", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		a := workspace.RepoPath(root, "a")
		gittest.Run(t, a, "branch", "done")
		branches := []any{
			map[string]any{"repo": "a", "branch": "done", "discardUnpushed": true},
			map[string]any{"repo": "b", "branch": "feature", "discardUnpushed": true},
		}

		Expect(runTool(t, tools, "repo_delete_branches", map[string]any{"branches": branches})).Error().To(MatchError(ContainSubstring("checked out")))
		Expect(gittest.Run(t, a, "branch", "--list", "done")).NotTo(BeEmpty(), "done was deleted although the request was refused")
		Expect(runTool(t, tools, "repo_delete_branches", map[string]any{"branches": branches[:1]})).Error().NotTo(HaveOccurred())
		Expect(gittest.Run(t, a, "branch", "--list", "done")).To(Equal(""), "done should be deleted")
	})

	ginkgo.It("reject deletion when a reviewed tip has moved", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		a, b := workspace.RepoPath(root, "a"), workspace.RepoPath(root, "b")
		for _, repo := range []string{a, b} {
			gittest.Run(t, repo, "branch", "done")
		}
		reviewed := gittest.Run(t, b, "rev-parse", "done")
		gittest.Commit(t, b, "later", "unreviewed work")
		gittest.Run(t, b, "branch", "-f", "done", "HEAD")

		branches := []any{
			map[string]any{"repo": "a", "branch": "done", "discardUnpushed": true},
			map[string]any{"repo": "b", "branch": "done", "discardUnpushed": true, "expectedTip": reviewed},
		}
		Expect(runTool(t, tools, "repo_delete_branches", map[string]any{"branches": branches})).Error().To(MatchError(ContainSubstring("b: done changed")))
		for _, repo := range []string{a, b} {
			Expect(gittest.Run(t, repo, "rev-parse", "done")).To(Equal(gittest.Run(t, repo, "rev-parse", "HEAD")))
		}
	})

	ginkgo.It("prune only worktrees with missing folders", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		Expect(os.RemoveAll(overlay.WorktreePath(root, "ov", "a"))).To(Succeed())

		Expect(runTool(t, tools, "repo_prune_worktrees", map[string]any{"repos": []any{"a", "b"}})).Error().NotTo(HaveOccurred())
		// a's worktree is no longer listed, so its branch is free; b's folder still exists.
		Expect(gittest.Run(t, workspace.RepoPath(root, "a"), "worktree", "list")).NotTo(ContainSubstring("feature"), "a's worktree should be forgotten")
		Expect(gittest.Run(t, workspace.RepoPath(root, "b"), "worktree", "list")).To(ContainSubstring("feature"), "b's worktree should be left alone")
		Expect(runTool(t, tools, "repo_prune_worktrees", map[string]any{"repos": []any{}})).Error().To(HaveOccurred(), "choosing no repo should be refused")
	})

	ginkgo.It("identify overlay worktrees and refresh the overview after a job", func() {
		t := ginkgo.GinkgoTB()
		root, tools := gitWorkspace(t)
		changed := func() int {
			t.Helper()
			repos, err := callTool[[]workspace.RepoOverview](t, tools, "repo_overview", nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(repos).To(HaveLen(2))
			Expect(repos[0].Checkouts).To(HaveLen(2))
			if wt := repos[0].Checkouts[1]; wt.Overlay != "ov" || wt.Branch != "feature" {
				ginkgo.Fail(fmt.Sprintf("the worktree should be ov's: %+v", wt))
			}
			return repos[0].Checkouts[0].Changed
		}

		Expect(changed()).To(BeNumerically("==", 0), "a starts clean")
		gittest.Write(t, workspace.RepoPath(root, "a"), "new", "x")
		Expect(changed()).To(BeNumerically("==", 0), "the overview should be kept for a few seconds")
		job := tools.d.Jobs.Start("any job", func(context.Context, func(string)) error { return nil })
		Expect(tools.d.Jobs.Wait(context.Background(), job.ID)).Error().NotTo(HaveOccurred())
		Expect(changed()).To(BeNumerically("==", 1), "a job that ended may have changed the repos, so the overview should be read again")
	})
})
