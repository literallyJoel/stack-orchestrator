package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func checkUpdate(t testing.TB, shared bool) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	gittest.Run(t, root, "init", "-q", "--bare", "-b", "main", origin)
	seed := filepath.Join(root, "seed")
	gittest.Run(t, root, "clone", "-q", origin, seed)
	gittest.Write(t, seed, "a.txt", "one\n")
	gittest.Run(t, seed, "add", ".")
	gittest.Run(t, seed, "commit", "-qm", "one")
	gittest.Run(t, seed, "push", "-q", "origin", "main")

	work := filepath.Join(root, "work")
	gittest.Run(t, root, "clone", "-q", origin, work)
	gittest.Write(t, seed, "b.txt", "two\n")
	gittest.Run(t, seed, "add", ".")
	gittest.Run(t, seed, "commit", "-qm", "two")
	gittest.Run(t, seed, "push", "-q", "origin", "main")
	gittest.Run(t, work, "config", "user.name", "Test")
	gittest.Run(t, work, "config", "user.email", "test@example.invalid")
	log := func(string) {}
	var older, newer string
	if shared {
		peer := filepath.Join(root, "peer")
		gittest.Run(t, work, "worktree", "add", "-b", "peer", peer)
		pushPeerStash := func(message string) string {
			gittest.Write(t, peer, "peer-only", message)
			gittest.Run(t, peer, "stash", "push", "--include-untracked", "-m", message)
			return gittest.Run(t, peer, "rev-parse", "refs/stash")
		}
		older = pushPeerStash("before update")
		log = func(string) {
			if newer == "" {
				newer = pushPeerStash("during update")
			}
		}
	}
	gittest.Write(t, work, "a.txt", "staged\n")
	gittest.Run(t, work, "add", "a.txt")
	gittest.Write(t, work, "a.txt", "local edit\n")
	gittest.Write(t, work, "new.txt", "untracked\n")
	gittest.Run(t, work, "fetch", "-q")

	Expect(FastForward(work, true)(context.Background(), log)).To(Succeed())
	if _, err := os.Stat(filepath.Join(work, "b.txt")); err != nil {
		ginkgo.Fail("the upstream commit should be pulled in")
	}
	Expect(gittest.Run(t, work, "show", ":a.txt")).To(Equal("staged"))
	if got, err := os.ReadFile(filepath.Join(work, "a.txt")); err != nil || string(got) != "local edit\n" {
		ginkgo.Fail(fmt.Sprintf("tracked edit not reapplied: %q", got))
	}
	if _, err := os.Stat(filepath.Join(work, "new.txt")); err != nil {
		ginkgo.Fail("untracked file not reapplied")
	}
	list := gittest.Run(t, work, "stash", "list", "--format=%H")
	if shared {
		refs := strings.Fields(list)
		Expect(refs).To(HaveLen(3))
		Expect(refs[0]).To(Equal(newer))
		Expect(refs[2]).To(Equal(older))
		if _, err := os.Stat(filepath.Join(work, "peer-only")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("peer changes applied to update worktree: %v", err))
		}
	} else if list != "" {
		ginkgo.Fail(fmt.Sprintf("the stash should be empty after a clean reapply, got %q", list))
	}
}

var _ = ginkgo.Describe("Fast-forward jobs", func() {
	ginkgo.DescribeTable("stash and restore local changes", func(shared bool) {
		checkUpdate(ginkgo.GinkgoTB(), shared)
	},
		ginkgo.Entry("sole stash", false),
		ginkgo.Entry("shared stash list", true),
	)
})
