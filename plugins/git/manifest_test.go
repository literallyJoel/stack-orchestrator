package main

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Git plugin manifest", func() {
	// Everything of the agent-assisted actions is marked with the feature, which
	// needs the Agents plugin and only optionally, so the app and agents see none
	// of it without Agents, and the rest of the plugin is unchanged.
	ginkgo.It("marks agent placements and settings as optional", func() {
		m, err := manifest.Load(".")
		Expect(err).NotTo(HaveOccurred())
		i := slices.IndexFunc(m.Features, func(f manifest.Feature) bool { return f.ID == "agentAssist" })
		Expect(i).To(BeNumerically(">=", 0))
		Expect(m.Features[i].Plugins).To(HaveLen(1))
		Expect(m.Features[i].Plugins[0].ID).To(Equal("agents"))
		if slices.ContainsFunc(m.Dependencies.Required, func(d manifest.Dependency) bool { return d.ID == "agents" }) || !m.Dependencies.Lists("agents") {
			ginkgo.Fail(fmt.Sprintf("agents must be an optional dependency: %+v", m.Dependencies))
		}

		var marked []string
		for _, p := range m.UI.Placements {
			if p.Feature == "agentAssist" {
				marked = append(marked, p.ID)
			}
		}
		if want := []string{"summary"}; !slices.Equal(marked, want) {
			ginkgo.Fail(fmt.Sprintf("placements of the feature = %v, want %v; the rest are drawn without Agents", marked, want))
		}

		var schema struct {
			Properties map[string]struct {
				Feature string `json:"feature"`
			} `json:"properties"`
		}
		Expect(json.Unmarshal(m.Settings, &schema)).To(Succeed())
		Expect(schema.Properties["assistAgent"].Feature).To(Equal("agentAssist"), "the agent setting should be hidden without Agents")
		for name, p := range schema.Properties {
			if p.Feature == "agentAssist" && name != "assistAgent" {
				ginkgo.Fail(fmt.Sprintf("%s belongs to the feature, but works without Agents", name))
			}
		}
		for _, tool := range m.MCP.Tools {
			Expect(tool.Feature).NotTo(Equal("agentAssist"))
		}
	})
})
