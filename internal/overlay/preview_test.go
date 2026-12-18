package overlay

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Overlay preview", func() {
	ginkgo.It("warns about missing repositories and branches held elsewhere", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, alpha, "branch", "feature/a")
		elsewhere := filepath.Join(t.TempDir(), "held")
		gittest.Run(t, alpha, "worktree", "add", elsewhere, "feature/a")

		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{
			{Repo: "alpha", Branch: "feature/a", Pre: config.Steps{{Name: "empty", Run: "  "}, {Name: "install", Run: "make install"}}},
			{Repo: "ghost", Branch: "main"},
		}}
		stack := config.Stack{ServiceRepos: map[string][]string{"web": {"alpha"}, "old": {"removed-repo"}}}

		p, err := Describe(context.Background(), root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		all := strings.Join(p.Warnings, "\n")
		Expect(p.Blocked).To(BeTrue(), "activation requires the missing repo and a free branch")
		for _, want := range []string{elsewhere, "ghost is not in the workspace", "old maps to removed-repo"} {
			Expect(all).To(ContainSubstring(want))
		}
		Expect(p.Repos).To(HaveLen(2))
		Expect(p.Repos[0].Exists).To(BeFalse())
		Expect(p.Repos[0].Pre).To(HaveLen(1))
		Expect(p.Repos[0].Pre[0]).To(Equal("install"))
		Expect(p.Rebuilt).To(HaveLen(1))
		Expect(p.Rebuilt[0]).To(Equal("web"))
		Expect(os.RemoveAll(elsewhere)).To(Succeed())
		p, err = Describe(ctx, root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Join(p.Warnings, "\n")).To(ContainSubstring("missing worktree"))

		gittest.Run(t, alpha, "worktree", "prune")
		wt := WorktreePath(root, o.ID, "alpha")
		Expect(os.MkdirAll(filepath.Dir(wt), 0755)).To(Succeed())
		gittest.Run(t, alpha, "worktree", "add", "--detach", wt, "HEAD")
		Expect(os.RemoveAll(wt)).To(Succeed())
		o.Repos[0].Branch = "main"
		p, err = Describe(ctx, root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Join(p.Warnings, "\n")).To(ContainSubstring("still registered"))
	})

	ginkgo.It("waits for a locked offline worktree to release its branch", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "alpha")
		drive := filepath.Join(t.TempDir(), "drive")
		offline := drive + "-offline"
		gittest.Run(t, repo, "worktree", "add", "-b", "portable", drive)
		gittest.Run(t, repo, "worktree", "lock", drive)
		Expect(os.Rename(drive, offline)).To(Succeed())
		o := config.Overlay{ID: "review", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "portable"}}}
		p, err := Describe(ctx, root, config.Stack{}, o)
		message := strings.Join(p.Warnings, " ")
		Expect(err).NotTo(HaveOccurred())
		Expect(p.Blocked).To(BeTrue())
		Expect(message).To(ContainSubstring("locked"))
		Expect(message).NotTo(ContainSubstring("Prune"))
		Expect(os.Rename(offline, drive)).To(Succeed())
		gittest.Run(t, drive, "switch", "--detach")
		p, err = Describe(ctx, root, config.Stack{}, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(p.Blocked).To(BeFalse())
	})

	ginkgo.It("maps a new service built inside the worktree", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "feature", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature"}}}
		runJob(t, Provision(root, o.ID, o.Repos))
		stack := config.Stack{ComposeFiles: []string{filepath.Join(root, "alpha", "compose.yaml")}}
		path := WorktreePath(root, o.ID, "alpha")
		Expect(os.WriteFile(filepath.Join(path, "resolved.json"), mustJSON(t, map[string]any{"services": map[string]any{"added": map[string]any{"build": map[string]string{"context": path}}}}), 0o600)).To(Succeed())
		dir := t.TempDir()
		docker := `#!/bin/sh
if [ -f resolved.json ]; then cat resolved.json; else echo '{"services":{}}'; fi
`
		Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		got, err := Describe(context.Background(), root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Added).To(HaveLen(1))
		Expect(slices.Equal(got.Added[0].Suggested, []string{"alpha"})).To(BeTrue())

		gittest.Run(t, path, "branch", "other")
		o.Repos[0].Branch = "other"
		got, err = Describe(ctx, root, stack, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.ComposePending).To(BeTrue())
		Expect(got.Added).To(BeEmpty())
		Expect(strings.Join(got.Warnings, " ")).To(ContainSubstring("other"))
	})
})
