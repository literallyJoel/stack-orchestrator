package overlay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Overlay provisioning", func() {
	ginkgo.It("replaces empty leftover folders", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		alpha := gittest.NewRepo(t, root, "alpha")
		gittest.Run(t, alpha, "branch", "feature/x")
		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "feature/x"}}
		target := WorktreePath(root, "login", "alpha")
		Expect(os.MkdirAll(target, 0o755)).To(Succeed())

		runJob(t, Provision(root, "login", repos))
		if _, err := os.Stat(filepath.Join(target, ".git")); err != nil {
			ginkgo.Fail(fmt.Sprintf("the empty leftover should be replaced by a worktree: %v", err))
		}
		if _, err := os.Stat(filepath.Join(target, "README")); err != nil {
			ginkgo.Fail(fmt.Sprintf("the worktree should hold the tracked files: %v", err))
		}
	})

	ginkgo.It("checks every branch before creating any worktree", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		gittest.NewRepo(t, root, "alpha")
		beta := gittest.NewRepo(t, root, "beta")
		gittest.Run(t, beta, "switch", "-c", "feature")
		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "feature"}, {Repo: "beta", Branch: "feature"}}
		err := Provision(root, "review", repos)(ctx, func(string) {})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("beta"))
		if _, err := os.Stat(WorktreePath(root, "review", "alpha")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("alpha should be untouched: %v", err))
		}
	})

	ginkgo.It("refuses to overwrite an unrelated folder", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		gittest.NewRepo(t, root, "alpha")
		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "feature/x"}}
		target := WorktreePath(root, "login", "alpha")
		Expect(os.MkdirAll(target, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(target, "mine.txt"), []byte("x"), 0o644)).To(Succeed())
		Expect(Provision(root, "login", repos)(context.Background(), func(string) {})).To(HaveOccurred(), "a non-empty folder that is not a worktree must be reported, not skipped")
		if _, err := os.Stat(filepath.Join(target, "mine.txt")); err != nil {
			ginkgo.Fail("the folder's contents must not be removed")
		}
	})

	ginkgo.It("takes a default branch snapshot without modifying the canonical checkout", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "alpha")
		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "main"}}
		target := WorktreePath(root, "snapshot", "alpha")
		base := gittest.Run(t, repo, "rev-parse", "HEAD")

		runJob(t, Provision(root, "snapshot", repos))
		Expect(gittest.Run(t, target, "rev-parse", "--abbrev-ref", "HEAD")).To(Equal("HEAD"))
		Expect(gittest.Run(t, repo, "rev-parse", "--abbrev-ref", "HEAD")).To(Equal("main"))
		gittest.Run(t, repo, "commit", "--allow-empty", "-m", "new canonical commit")
		runJob(t, Provision(root, "snapshot", repos))
		Expect(gittest.Run(t, target, "rev-parse", "HEAD")).To(Equal(base))

		runJob(t, SetBranch(root, "snapshot", "alpha", "main"))
		Expect(gittest.Run(t, target, "rev-parse", "HEAD")).To(Equal(gittest.Run(t, repo, "rev-parse", "HEAD")))
		gittest.Run(t, target, "commit", "--allow-empty", "-m", "overlay commit")
		runJob(t, Provision(root, "snapshot", repos))
		log := func(string) {}
		ctx := context.Background()
		Expect(SetBranch(root, "snapshot", "alpha", "main")(ctx, log)).To(HaveOccurred(), "refresh would abandon a detached commit")
		Expect(Teardown(root, "snapshot", []string{"alpha"}, workspace.RemoveClean, nil)(ctx, log)).To(HaveOccurred(), "teardown would abandon a detached commit")
		gittest.Run(t, target, "branch", "keep-overlay-commit")
		runJob(t, Teardown(root, "snapshot", []string{"alpha"}, workspace.RemoveClean, nil))
		if _, err := os.Stat(filepath.Join(repo, "README")); err != nil {
			ginkgo.Fail(fmt.Sprintf("canonical files were affected: %v", err))
		}
	})

	ginkgo.It("rejects unsafe paths without changing the workspace", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		gittest.NewRepo(t, root, "alpha")
		for _, name := range []string{".", ".."} {
			Expect(ID(name)).Error().To(HaveOccurred(), "accepted unusable overlay name %q", name)
		}
		Expect(Define(root, "../outside", func(*config.Overlay, bool) error { return nil })).To(HaveOccurred(), "saved a recovery record outside the overlay folder")
		repos := []config.OverlayRepo{{Repo: "alpha", Branch: "work"}, {Repo: "../other", Branch: "main"}}
		Expect(Provision(root, "review", repos)(context.Background(), func(string) {})).To(HaveOccurred(), "accepted an overlay containing a repository path")
		if _, err := os.Stat(Dir(root, "review")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("created part of the overlay before validation: %v", err))
		}
	})

	ginkgo.It("copies local files while excluding dependencies", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "alpha")
		write := func(p, s string) {
			t.Helper()
			Expect(os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(repo, p), []byte(s), 0o644)).To(Succeed())
		}
		write(".gitignore", "local/\n.env\nnode_modules/\nnode_modules_backup/\n")
		write("local/config with spaces.yaml", "secret: 1\n")
		write(".env", "A=1\n")
		write("node_modules/pkg/index.js", "x\n")
		write("admin/web/app.js", "x\n")
		gittest.Run(t, repo, "add", ".gitignore", "admin/web/app.js")
		gittest.Run(t, repo, "commit", "-m", "app")
		write("admin/web/node_modules/pkg/index.js", "x\n")
		write("node_modules_backup/x", "x\n")

		runJob(t, Provision(root, "copy", []config.OverlayRepo{{Repo: "alpha", Branch: "feature/copy"}}))
		target := WorktreePath(root, "copy", "alpha")
		for _, p := range []string{"local/config with spaces.yaml", ".env", "node_modules_backup/x"} {
			if _, err := os.Stat(filepath.Join(target, p)); err != nil {
				ginkgo.Fail(fmt.Sprintf("%s should be copied: %v", p, err))
			}
		}
		for _, p := range []string{"node_modules", "admin/web/node_modules"} {
			if _, err := os.Stat(filepath.Join(target, p)); !os.IsNotExist(err) {
				ginkgo.Fail(fmt.Sprintf("%s should not be copied", p))
			}
		}
	})
})
