package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Worktree removal", func() {
	ginkgo.It("stashes modified and untracked files", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		worktree := filepath.Join(root, "linked")
		gittest.Run(t, repo, "worktree", "add", "-b", "work", worktree)
		for name, content := range map[string]string{"README": "updated\n", "new file.txt": "unsaved\n"} {
			Expect(os.WriteFile(filepath.Join(worktree, name), []byte(content), 0o600)).To(Succeed())
		}
		ctx := context.Background()
		log := func(string) {}
		preview, err := InspectRemoval(ctx, "main", worktree)
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(preview.Modified, []string{"README"})).To(BeTrue())
		Expect(slices.Equal(preview.Untracked, []string{"new file.txt"})).To(BeTrue())
		Expect(RemoveLinked(ctx, repo, worktree, RemoveClean, "", log)).To(HaveOccurred(), "ordinary removal accepted local files")
		// Worktree stashes require an identity. Configure it only in this fixture.
		gittest.Run(t, repo, "config", "user.name", "Test")
		gittest.Run(t, repo, "config", "user.email", "test@example.invalid")
		Expect(RemoveLinked(ctx, repo, worktree, StashAndRemove, "", log)).To(Succeed())
		if _, err := os.Stat(worktree); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("worktree still exists: %v", err))
		}
		files := gittest.Run(t, repo, "stash", "show", "--include-untracked", "--name-only")
		Expect(files).To(ContainSubstring("README"))
		Expect(files).To(ContainSubstring("new file.txt"))
		gittest.Run(t, repo, "show-ref", "--verify", "refs/heads/work")
	})

	ginkgo.It("requires an unlocked worktree for discard", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		worktree := filepath.Join(root, "linked")
		gittest.Run(t, repo, "worktree", "add", "-b", "work", worktree)
		Expect(os.WriteFile(filepath.Join(worktree, "untracked"), []byte("delete on confirmation"), 0o600)).To(Succeed())
		ctx, log := context.Background(), func(string) {}
		preview, err := InspectRemoval(ctx, "main", worktree)
		Expect(err).NotTo(HaveOccurred())
		gittest.Run(t, repo, "worktree", "lock", worktree)
		if err := RemoveLinked(ctx, repo, worktree, DiscardAndRemove, preview.ReviewID, log); err == nil || !strings.Contains(err.Error(), "locked") {
			ginkgo.Fail(fmt.Sprintf("locked worktree accepted discard: %v", err))
		}
		gittest.Run(t, repo, "worktree", "unlock", worktree)
		Expect(os.WriteFile(filepath.Join(worktree, "newer"), []byte("created after review"), 0o600)).To(Succeed())
		Expect(RemoveLinked(ctx, repo, worktree, DiscardAndRemove, preview.ReviewID, log)).To(HaveOccurred(), "discard accepted files added after review")
		preview, err = InspectRemoval(ctx, "main", worktree)
		Expect(err).NotTo(HaveOccurred())
		Expect(RemoveLinked(ctx, repo, worktree, DiscardAndRemove, preview.ReviewID, log)).To(Succeed())
		if _, err := os.Stat(worktree); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("worktree still exists: %v", err))
		}
		Expect(gittest.Run(t, repo, "stash", "list")).To(Equal(""))
	})

	ginkgo.It("refuses discard when a reviewed file has changed", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		worktree := filepath.Join(root, "linked")
		gittest.Run(t, repo, "worktree", "add", "-b", "work", worktree)
		gittest.Write(t, worktree, "local", "before")
		gittest.Write(t, worktree, "README", "stage 1")
		gittest.Run(t, worktree, "add", "README")
		gittest.Write(t, worktree, "README", "editing")
		link := filepath.Join(worktree, "link")
		Expect(os.Symlink("missing-a", link)).To(Succeed())
		check := func(name string, edit func()) {
			t.Helper()
			preview, err := InspectRemoval(ctx, "main", worktree)
			Expect(err).NotTo(HaveOccurred())
			edit()
			err = RemoveLinked(ctx, repo, worktree, DiscardAndRemove, preview.ReviewID, func(string) {})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("changed since"), "%s", name)
		}
		check("untracked", func() { gittest.Write(t, worktree, "local", "edited") })
		check("unstaged", func() { gittest.Write(t, worktree, "README", "updated") })
		check("staged only", func() {
			gittest.Write(t, worktree, "README", "stage 2")
			gittest.Run(t, worktree, "add", "README")
			gittest.Write(t, worktree, "README", "updated")
		})
		check("link target", func() {
			Expect(os.Remove(link)).To(Succeed())
			Expect(os.Symlink("missing-b", link)).To(Succeed())
		})
	})

	ginkgo.It("protects nested untracked repositories", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		worktree := filepath.Join(root, "linked")
		gittest.Run(t, repo, "worktree", "add", "-b", "work", worktree)
		nested := gittest.NewRepo(t, worktree, "nested")
		gittest.Write(t, nested, "local", "newer than git")
		preview, err := InspectRemoval(ctx, "main", worktree)
		Expect(err).NotTo(HaveOccurred())
		for _, mode := range []RemovalMode{DiscardAndRemove, StashAndRemove} {
			Expect(RemoveLinked(ctx, repo, worktree, mode, preview.ReviewID, func(string) {})).To(HaveOccurred())
		}
		Expect(os.Stat(filepath.Join(nested, "local"))).Error().NotTo(HaveOccurred())
	})
})
