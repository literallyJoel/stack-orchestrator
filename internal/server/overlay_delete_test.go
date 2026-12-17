package server

import (
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Overlay deletion", func() {
	ginkgo.It("leaves an orphan only when worktrees remain", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		for _, id := range []string{"unused", "kept"} {
			Expect(overlay.Define(root, id, func(o *config.Overlay, _ bool) error {
				o.Repos = []config.OverlayRepo{{Repo: "api", Branch: "fix/" + id}}
				return nil
			})).To(Succeed())
		}
		// A folder beside the record stands in for a worktree left on disk.
		Expect(os.Mkdir(filepath.Join(overlay.Dir(root, "kept"), "api"), 0o700)).To(Succeed())
		overlays := &OverlayService{d: d}
		for _, id := range []string{"unused", "kept"} {
			Expect(overlays.Delete(id)).To(Succeed())
		}
		Expect(os.Stat(overlay.Dir(root, "unused"))).Error().To(MatchError(os.ErrNotExist))
		orphans, err := overlays.Orphans()
		Expect(err).NotTo(HaveOccurred())
		Expect(orphans).To(HaveLen(1))
		Expect(orphans[0].ID).To(Equal("kept"))
		Expect(overlays.Delete("../escape")).To(HaveOccurred(), "deleting an overlay ID that is a path succeeded")
	})
})
