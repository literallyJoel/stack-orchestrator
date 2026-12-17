package overlay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func wantCarried(t testing.TB, dir, branch string) {
	t.Helper()
	Expect(workspace.CurrentBranch(t.Context(), dir)).To(Equal(branch))
	unstaged := gittest.Run(t, dir, "diff", "--name-only")
	staged := gittest.Run(t, dir, "diff", "--cached", "--name-only")
	untracked := gittest.Run(t, dir, "ls-files", "--others", "--exclude-standard")
	Expect(unstaged).To(Equal("README"))
	Expect(staged).To(Equal("staged"))
	Expect(untracked).To(Equal("untracked"))
	if _, err := os.Stat(filepath.Join(dir, "committed")); err != nil {
		ginkgo.Fail(fmt.Sprintf("%s is missing the branch's commit: %v", dir, err))
	}
}

var _ = ginkgo.Describe("Moving work between checkouts", func() {
	ginkgo.It("carries uncommitted changes through Park and Bring into main", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, repo, "switch", "-q", "-c", "feature/a")
		gittest.Write(t, repo, "committed", "1")
		gittest.Run(t, repo, "add", "committed")
		gittest.Run(t, repo, "commit", "-q", "-m", "work")
		gittest.Write(t, repo, "README", "edited\n")
		gittest.Write(t, repo, "staged", "s")
		gittest.Run(t, repo, "add", "staged")
		gittest.Write(t, repo, "untracked", "u")

		Expect(CheckPark(ctx, root, "parked", []string{"beta"})).Error().To(HaveOccurred(), "a missing repo was accepted")
		Expect(CheckPark(ctx, root, "parked", []string{"alpha", "alpha"})).Error().To(HaveOccurred(), "the same checkout was accepted twice")
		parked, err := CheckPark(ctx, root, "parked", []string{"alpha"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parked).To(HaveLen(1))
		Expect(parked[0].Branch).To(Equal("feature/a"))
		runJob(t, Park(root, "parked", parked))

		worktree := WorktreePath(root, "parked", "alpha")
		Expect(workspace.CurrentBranch(ctx, repo)).To(Equal("main"))
		Expect(workspace.Clean(ctx, repo)).To(Succeed())
		wantCarried(t, worktree, "feature/a")
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		o, err := set.FindOverlay("parked")
		Expect(err).NotTo(HaveOccurred())
		Expect(o.Repos).To(HaveLen(1))
		Expect(o.Repos[0].Repo).To(Equal("alpha"))
		Expect(o.Repos[0].Branch).To(Equal("feature/a"))
		Expect(CheckPark(ctx, root, "again", []string{"alpha"})).Error().To(MatchError(ContainSubstring("already on main")))

		gittest.Write(t, repo, "main-edit", "m")
		Expect(CheckBringIntoMain(ctx, root, o)).To(HaveOccurred(), "bringing work into a main checkout with its own changes was allowed")
		Expect(os.Remove(filepath.Join(repo, "main-edit"))).To(Succeed())
		Expect(CheckBringIntoMain(ctx, root, o)).To(Succeed())
		runJob(t, BringIntoMain(root, config.Stack{}, o, false))
		wantCarried(t, repo, "feature/a")
		if _, err := os.Stat(Dir(root, "parked")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("the overlay folder remains: %v", err))
		}
		if set, err := config.LoadSettings(root); err != nil || len(set.Overlays) != 0 {
			ginkgo.Fail(fmt.Sprintf("the overlay remains: %+v, %v", set.Overlays, err))
		}
		Expect(gittest.Run(t, repo, "stash", "list")).To(Equal(""))
	})

	ginkgo.It("restores changes to their original branch after a failed Park", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, repo, "switch", "-q", "-c", "feature")
		gittest.Write(t, repo, "README", "unfinished\n")
		noop := func(string) {}
		carried, err := workspace.CarryChanges(specCtx, repo, "feature", "park", noop)
		Expect(err).NotTo(HaveOccurred())
		gittest.Run(t, repo, "switch", "-q", "main")
		ctx, cancel := context.WithCancel(specCtx)
		cancel()
		stash := gittest.Run(t, repo, "rev-parse", "refs/stash")
		if err := carried.Apply(ctx, repo, noop); err == nil || !strings.Contains(err.Error(), stash) {
			ginkgo.Fail(fmt.Sprintf("expected recovery instructions naming %s, got %v", stash, err))
		}
		Expect(workspace.Clean(specCtx, repo)).To(Succeed())
		gittest.Run(t, repo, "switch", "-q", "feature")
		Expect(carried.Apply(ctx, repo, noop)).To(Succeed())
		if data, err := os.ReadFile(filepath.Join(repo, "README")); err != nil || string(data) != "unfinished\n" {
			ginkgo.Fail(fmt.Sprintf("recovered file = %q, %v", data, err))
		}
	})

	ginkgo.It("parks only repositories that still match the preview", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		for _, name := range []string{"alpha", "beta"} {
			repo := gittest.NewRepo(t, root, name)
			gittest.Run(t, repo, "switch", "-q", "-c", "feature")
		}
		repos, err := CheckPark(ctx, root, "parked", []string{"alpha", "beta"})
		Expect(err).NotTo(HaveOccurred())
		beta := workspace.RepoPath(root, "beta")
		gittest.Run(t, beta, "switch", "-q", "-c", "other")
		Expect(Park(root, "parked", repos)(ctx, func(string) {})).To(HaveOccurred(), "unexpected success with changed branch")
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		o, err := set.FindOverlay("parked")
		Expect(err).NotTo(HaveOccurred())
		Expect(o.Repos).To(HaveLen(1))
		Expect(o.Repos[0].Repo).To(Equal("alpha"))
		Expect(workspace.CurrentBranch(ctx, beta)).To(Equal("other"))
	})
})
