package server

import (
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Server contract", func() {
	ginkgo.It("covers method names and JSON shapes", func() {
		s := New("", nil)
		described := s.RPC.Describe()
		for _, want := range []string{
			"OverlayService.Use(string,){",
			"SettingsService.Get(){",
			"previousOverlayId:*string;",
		} {
			Expect(described).To(ContainSubstring(want))
		}
		Expect(s.Contract()).To(Equal(New("", nil).Contract()))
		Expect(s.Contract()).To(HaveLen(16))
	})

	// A plugin whose ID is a core API namespace could not be told from the core's
	// own methods, so the manifest schema must reserve every namespace the core
	// API serves.
	ginkgo.It("reserves every core API namespace as a plugin ID", func() {
		t := ginkgo.GinkgoTB()
		parse := func(id string) error {
			data := fmt.Sprintf(`{"id":%q, "name":"Example", "version":"1.0.0",
        "contracts":{"protocol":"^0.1.0", "coreApi":"^0.1.0"},
        "server":{"command":["bin/example"]}}`, id)
			_, err := manifest.Parse([]byte(data))
			return err
		}
		Expect(parse("example")).To(Succeed())
		seen := map[string]bool{}
		for _, method := range New(t.TempDir(), nil).CoreAPI().Methods() {
			namespace, _, _ := strings.Cut(method, ".")
			if seen[namespace] {
				continue
			}
			seen[namespace] = true
			Expect(parse(namespace)).To(HaveOccurred())
		}
	})
})
