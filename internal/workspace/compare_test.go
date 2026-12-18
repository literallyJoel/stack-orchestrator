package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Git comparisons", func() {
	ginkgo.It("list heads, commits and changed files since divergence", func() {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "repo")
		gittest.Commit(t, repo, "old", "one\ntwo\nthree\nfour\n")
		gittest.Run(t, repo, "switch", "-q", "-c", "feature")
		gittest.Commit(t, repo, "README", "x\ny\n")
		gittest.Run(t, repo, "mv", "old", "new")
		gittest.Run(t, repo, "commit", "-q", "-m", "rename")
		gittest.Run(t, repo, "switch", "-q", "main")
		gittest.Commit(t, repo, "only-on-main", "x")

		c, err := Compare(context.Background(), repo, "main", "feature")
		Expect(err).NotTo(HaveOccurred())
		subjects := []string{}
		for _, commit := range c.Commits {
			subjects = append(subjects, commit.Subject)
		}
		Expect(c.TotalCommits).To(BeNumerically("==", 2))
		Expect(subjects).To(Equal([]string{"rename", "change README"}))
		want := []FileChange{{Path: "README", Insertions: 1}, {Path: "new", OldPath: "old"}}
		Expect(c.Files).To(Equal(want))
		Expect(c.Insertions).To(BeNumerically("==", 1))
		Expect(c.Deletions).To(BeNumerically("==", 0))
	})

	ginkgo.It("identify conflicting files without changing the checkout", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		repo := gittest.NewRepo(t, t.TempDir(), "repo")
		gittest.Run(t, repo, "switch", "-q", "-c", "clash")
		gittest.Commit(t, repo, "README", "theirs\n")
		gittest.Run(t, repo, "switch", "-q", "-c", "clean", "main")
		gittest.Commit(t, repo, "other", "x")
		gittest.Run(t, repo, "switch", "-q", "main")
		gittest.Commit(t, repo, "README", "ours\n")
		head := gittest.Run(t, repo, "rev-parse", "HEAD")

		conflicts, err := MergeConflicts(ctx, repo, "main", "clash")
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(conflicts, []string{"README"})).To(BeTrue())
		if conflicts, err := MergeConflicts(ctx, repo, "main", "clean"); err != nil || len(conflicts) != 0 {
			ginkgo.Fail(fmt.Sprintf("clean: %v, %v", conflicts, err))
		}
		Expect(MergeConflicts(ctx, repo, "main", "absent")).Error().To(HaveOccurred(), "an unknown branch should be an error, not a clean merge")
		Expect(gittest.Run(t, repo, "rev-parse", "HEAD")).To(Equal(head))
		Expect(gittest.Run(t, repo, "status", "--porcelain")).To(Equal(""))
	})

	ginkgo.It("distinguish pushed and unpushed commits", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		root := t.TempDir()
		origin := gittest.NewRepo(t, root, "origin")
		gittest.Run(t, root, "clone", "-q", origin, "clone")
		repo := filepath.Join(root, "clone")
		commit := gittest.Commit(t, repo, "new", "x")

		if pushed, err := CommitPushed(ctx, repo, commit); err != nil || pushed {
			ginkgo.Fail(fmt.Sprintf("before the push: %v, %v", pushed, err))
		}
		Expect(Unpushed(ctx, repo, "HEAD")).To(Equal(1))
		gittest.Run(t, repo, "push", "-q", "origin", "HEAD:refs/heads/other")
		if pushed, err := CommitPushed(ctx, repo, commit); err != nil || !pushed {
			ginkgo.Fail(fmt.Sprintf("after the push: %v, %v", pushed, err))
		}
		Expect(Unpushed(ctx, repo, "HEAD")).To(Equal(0))
		Expect(CommitPushed(ctx, repo, "0123456789abcdef0123456789abcdef01234567")).Error().To(HaveOccurred(), "an unknown commit should be an error")
	})

	ginkgo.It("drop the stash identified by its hash", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		repo := gittest.NewRepo(t, t.TempDir(), "repo")
		gittest.Write(t, repo, "README", "first\n")
		gittest.Run(t, repo, "stash", "push", "-q", "-m", "first")
		gittest.Write(t, repo, "README", "second\n")
		gittest.Run(t, repo, "stash", "push", "-q", "-m", "second")

		list, err := Stashes(ctx, repo)
		Expect(err).NotTo(HaveOccurred())
		Expect(list).To(HaveLen(2))
		Expect(list[1].Ref).To(Equal("stash@{1}"))
		Expect(list[1].Time).NotTo(BeNumerically("==", 0))
		Expect(DropStash(ctx, repo, list[1].Hash)).To(Succeed())
		if left, _ := Stashes(ctx, repo); len(left) != 1 || left[0].Hash != list[0].Hash {
			ginkgo.Fail(fmt.Sprintf("the newer stash should be the one left: %+v", left))
		}
	})
})
