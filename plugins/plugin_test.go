package plugins_test

import (
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Bundled plugins", func() {
	ginkgo.It("declare valid and consistent manifests", func() {
		files, err := filepath.Glob("*/plugin.json")
		Expect(err).NotTo(HaveOccurred())
		Expect(files).NotTo(BeEmpty(), "no plugin manifests found")
		for _, file := range files {
			data, err := os.ReadFile(file)
			Expect(err).NotTo(HaveOccurred())
			m, err := manifest.Parse(data)
			Expect(err).NotTo(HaveOccurred())
			Expect(m.ID).To(Equal(filepath.Dir(file)))
		}
	})
})
