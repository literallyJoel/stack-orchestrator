package overlay

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Worktree ownership", func() {
	ginkgo.It("identifies the overlay that owns a worktree", func() {
		root := "/work/sr"
		cases := map[string]string{
			WorktreePath(root, "feature-a", "secure"): "feature-a",
			Dir(root, "feature-a"):                    "feature-a",
			"/work/sr/secure-fix":                     "",
			"/work/sr/.worktrees-old/x/secure":        "",
			"/work/sr/.worktrees":                     "",
		}
		for path, want := range cases {
			Expect(OwnerOf(root, path)).To(Equal(want))
		}
	})
})
