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
			Repos: []config.OverlayRepo{{Repo: "secure", Branch: "feature/a"}},
			Env: map[string]string{
				"SECURE_DIR":  "{worktree:secure}/admin",
				"OVERLAY_DIR": "{overlay}",
				"PLAIN":       "x",
			},
		}
		want := []string{
			"OVERLAY_DIR=" + filepath.Join("/work", ".worktrees", "login"),
			"PLAIN=x",
			"SECURE_DIR=" + filepath.Join("/work", ".worktrees", "login", "secure") + "/admin",
		}
		Expect(Env(root, o)).To(Equal(want))
	})
})
