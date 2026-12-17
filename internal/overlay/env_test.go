package overlay

import (
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Overlay environment", func() {
	ginkgo.It("expands overlay and worktree placeholders", func() {
		root := "/work"
		o := config.Overlay{
			ID:    "login",
			Repos: []config.OverlayRepo{{Repo: "accounts", Branch: "feature/a"}},
			Env: map[string]string{
				"ACCOUNTS_DIR": "{worktree:accounts}/admin",
				"OVERLAY_DIR":  "{overlay}",
				"PLAIN":        "x",
			},
		}
		want := []string{
			"ACCOUNTS_DIR=" + filepath.Join("/work", ".worktrees", "login", "accounts") + "/admin",
			"OVERLAY_DIR=" + filepath.Join("/work", ".worktrees", "login"),
			"PLAIN=x",
		}
		Expect(Env(root, o)).To(Equal(want))
	})
})
