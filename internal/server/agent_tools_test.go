package server

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// featurePlugin is a running plugin "git" with a tool of its feature
// agentAssist, which is on while on is true.
type featurePlugin struct{ on *bool }

func (featurePlugin) RunningManifests() []*manifest.Manifest {
	return []*manifest.Manifest{{ID: "git", MCP: &manifest.MCP{Tools: []manifest.Tool{
		{Name: "git.status", Badge: "read"},
		{Name: "git.summarise", Badge: "read", Feature: "agentAssist"},
	}}}}
}

func (p featurePlugin) FeatureLookup() host.FeatureLookup {
	enabled := *p.on
	return func(*manifest.Manifest) []host.Feature {
		return []host.Feature{{ID: "agentAssist", Available: enabled}}
	}
}

func (featurePlugin) CallTool(context.Context, string, map[string]any) (json.RawMessage, error) {
	return json.RawMessage(`"done"`), nil
}

var _ = ginkgo.Describe("Agent tool discovery", func() {
	ginkgo.It("exposes feature tools only while the feature is enabled", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		on := false
		a := newAgentTools(&Deps{AppDir: t.TempDir(), Emit: func(string, any) {}}, featurePlugin{&on})
		names := func() (out []string) {
			for _, tool := range a.declared() {
				out = append(out, tool.Name)
			}
			return out
		}
		if got := names(); len(got) != 1 || got[0] != "git.status" {
			ginkgo.Fail(fmt.Sprintf("with the feature off, tools = %q", got))
		}
		Expect(a.run(ctx, "claude-code", "git.summarise", nil)).Error().To(HaveOccurred(), "a tool of a feature that is off ran")
		on = true
		Expect(names()).To(HaveLen(2))
	})
})
