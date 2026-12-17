package server

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Running checkouts", func() {
	ginkgo.It("identify the branch used by each repository", func() {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		alpha := gittest.NewRepo(t, root, "alpha")
		beta := gittest.NewRepo(t, root, "beta")
		gittest.Run(t, beta, "switch", "-q", "-c", "feature/b")
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		stack := config.Stack{ID: "dev", ServiceRepos: map[string][]string{"web": {"beta", "alpha"}, "api": {"alpha"}}}
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(stack)
			set.ActiveStackID = "dev"
			set.PutOverlay(config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}})
			return nil
		})).To(Succeed())
		service := &StackService{d: &Deps{AppDir: app}}
		got, err := service.Checkouts("dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(2))
		Expect(got[0].Repo).To(Equal("alpha"))
		Expect(got[0].Branch).To(Equal("main"))
		Expect(got[0].OnDefault).To(BeTrue())
		Expect(got[0].Overlay).To(Equal(""))
		Expect(got[1].Repo).To(Equal("beta"))
		Expect(got[1].Branch).To(Equal("feature/b"))
		Expect(got[1].OnDefault).To(BeFalse())

		worktree := overlay.WorktreePath(root, "login", "alpha")
		Expect(os.MkdirAll(filepath.Dir(worktree), 0o750)).To(Succeed())
		gittest.Run(t, alpha, "worktree", "add", "-q", "-b", "feature/a", worktree)
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.ActiveOverlayID = "login"
			return nil
		})).To(Succeed())
		got, err = service.Checkouts("dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(got[0].Overlay).To(Equal("login"))
		Expect(got[0].Path).To(Equal(worktree))
		Expect(got[0].Branch).To(Equal("feature/a"))
		Expect(got[1].Overlay).To(Equal(""))
	})

	ginkgo.It("exclude folders outside the workspace inventory", func() {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		gittest.NewRepo(t, root, ".hidden")
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "dev", ServiceRepos: map[string][]string{"web": {".hidden"}}})
			return nil
		})).To(Succeed())
		dir := t.TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\ntouch git-was-called\n"), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		service := &StackService{d: &Deps{AppDir: app}}
		got, err := service.Checkouts("dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].Repo).To(Equal(".hidden"))
		Expect(got[0].Error).NotTo(BeEmpty())
		if _, err := os.Stat(filepath.Join(root, ".hidden", "git-was-called")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("Git ran in a hidden repo: %v", err))
		}
	})
})
