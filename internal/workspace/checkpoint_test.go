package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Checkpoints", func() {
	ginkgo.It("preserve working files and a restore point", func() {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "alpha")
		head := gittest.Run(t, repo, "rev-parse", "HEAD")

		gittest.Run(t, repo, "config", "user.name", "Test")
		gittest.Run(t, repo, "config", "user.email", "test@example.invalid")
		gittest.Write(t, repo, "README", "staged\n")
		gittest.Run(t, repo, "add", "README")
		gittest.Write(t, repo, "README", "edited\n")
		gittest.Write(t, repo, "new.txt", "untracked\n")

		Expect(Checkpoint(repo, "test")(context.Background(), func(string) {})).To(Succeed())
		Expect(gittest.Run(t, repo, "show", ":README")).To(Equal("staged"))
		if got, err := os.ReadFile(filepath.Join(repo, "README")); err != nil || string(got) != "edited\n" {
			ginkgo.Fail(fmt.Sprintf("tracked edit should be back in place: %q", got))
		}
		Expect(os.Stat(filepath.Join(repo, "new.txt"))).Error().NotTo(HaveOccurred())
		Expect(gittest.Run(t, repo, "rev-parse", "HEAD")).To(Equal(head), "a checkpoint must not move HEAD")
		Expect(gittest.Run(t, repo, "stash", "list")).To(ContainSubstring("orchestrator checkpoint test"))
	})

	ginkgo.It("leave clean checkouts alone", func() {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "clean")
		Expect(Checkpoint(repo, "test")(context.Background(), func(string) {})).To(Succeed())
		Expect(gittest.Run(t, repo, "stash", "list")).To(Equal(""))
	})
})
