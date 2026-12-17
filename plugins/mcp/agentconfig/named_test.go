package agentconfig_test

import (
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Named MCP servers", func() {
	ginkgo.Context("coexist in the agent configuration", func() {
		for _, a := range agentconfig.Agents("stack-orchestrator-client") {
			ginkgo.It(a.ID, func() {
				t := ginkgo.GinkgoTB()
				client := a.Own
				client.Path = filepath.Join(t.TempDir(), "config")
				server := registration(t, a.ID, client.Path)
				relay := agentconfig.Entry{URL: "http://127.0.0.1:47138/mcp", Token: "b"}
				errs := make(chan error, 2)
				go func() { _, err := server.Apply(entry); errs <- err }()
				go func() { _, err := client.Apply(relay); errs <- err }()
				for range 2 {
					Expect(<-errs).To(Succeed())
				}
				Expect(server.State(entry)).To(Equal(agentconfig.Current))
				Expect(client.State(relay)).To(Equal(agentconfig.Current))
				Expect(client.Remove()).Error().NotTo(HaveOccurred())
				Expect(client.State(relay)).To(Equal(agentconfig.Missing))
				Expect(server.State(entry)).To(Equal(agentconfig.Current))
			})
		}
	})
})
