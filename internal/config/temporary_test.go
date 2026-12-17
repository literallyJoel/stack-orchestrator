package config

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Temporary overlays", func() {
	ginkgo.It("stay out of exported settings", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		Expect(UpdateSettings(root, func(set *Settings) error {
			set.PutOverlay(Overlay{ID: "kept", Repos: []OverlayRepo{{Repo: "api", Branch: "fix/a"}}})
			set.PutOverlay(Overlay{ID: "temp-fix--b", Repos: []OverlayRepo{{Repo: "api", Branch: "fix/b"}}, Temporary: &TemporaryOverlay{}})
			return nil
		})).To(Succeed())
		data, err := Export(root, true)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(ContainSubstring("kept"))
		Expect(string(data)).NotTo(ContainSubstring("temp-fix"))
	})
})
