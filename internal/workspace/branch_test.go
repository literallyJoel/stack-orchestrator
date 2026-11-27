package workspace

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Branch landing", func() {
	ginkgo.It("creates a branch without checking it out", func() {
		t := ginkgo.GinkgoTB()
		repo := gittest.NewRepo(t, t.TempDir(), "repo")
		Expect(CreateBranch(context.Background(), repo, "feature/x", "")).To(Succeed())
		Expect(gittest.Run(t, repo, "branch", "--show-current")).To(Equal("main"))
		Expect(gittest.Run(t, repo, "rev-parse", "feature/x")).To(Equal(gittest.Run(t, repo, "rev-parse", "main")))
		Expect(CreateBranch(context.Background(), repo, "bad name..", "")).To(HaveOccurred(), "an invalid name was accepted")
	})
})
