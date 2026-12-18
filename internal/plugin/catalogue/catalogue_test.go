package catalogue

import (
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
)

var _ = ginkgo.Describe("Plugin catalogue", func() {
	ginkgo.It("selects the newest compatible build", func() {
		built := map[string]Archive{Platform: {}}
		c := Catalogue{Plugins: map[string][]Version{
			"agents": {
				{Version: "1.10.0", Archives: built},
				{Version: "2.0.0", Archives: built, Contracts: manifest.Contracts{CoreAPI: "^2.0.0"}},
				{Version: "1.11.0", Archives: map[string]Archive{"other": {}}},
				{Version: "1.9.1", Archives: built},
			},
		}}
		check := func(m *manifest.Manifest) []string { return m.Compatible(manifest.Contracts{CoreAPI: "1.0.0"}) }
		if got, ok := c.Latest("agents", check); !ok || got.Version != "1.10.0" {
			ginkgo.Fail(fmt.Sprintf("latest = %+v, %v", got, ok))
		}
		if _, ok := c.Latest("missing", check); ok {
			ginkgo.Fail("found a build of a missing plugin")
		}
	})
})
