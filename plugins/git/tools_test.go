package main

import (
	"maps"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Git tools", func() {
	// The tiers are the policy: reads need no asking, creating a local branch can
	// be undone, and what others see, or an agent could not take back, asks first.
	ginkgo.It("use permissions appropriate for each operation", func() {
		m, err := manifest.Load(".")
		Expect(err).NotTo(HaveOccurred())
		tiers := map[string]string{}
		for _, tool := range m.MCP.Tools {
			tiers[tool.Name] = tool.Badge
			if tool.Name == "git.open_pull_request" && !tool.AsksByDefault() {
				ginkgo.Fail("opening a pull request must ask first")
			}
		}
		want := map[string]string{
			"git.workspace_status":  "read",
			"git.overlay_changes":   "read",
			"git.create_branch_set": "reversible",
			"git.open_pull_request": "interrupting",
		}
		Expect(maps.Equal(tiers, want)).To(BeTrue())
		served := (&Service{}).tools()
		for name := range tiers {
			Expect(served[name]).NotTo(BeNil())
		}
		Expect(served).To(HaveLen(len(tiers)))
	})

	ginkgo.It("limit branch set creation to creating branches", func(ctx ginkgo.SpecContext) {
		core := &fakeCore{handlers: map[string]func([]any) (any, error){
			"repos.createBranch": succeeded,
		}}
		s := &Service{core: core}

		out, err := s.createBranchSetTool(ctx, branchSetInput{Branch: "feat/login", Repos: []string{"api", "web"}, Base: "release"})
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("Created feat/login in api, web."))
		created := object(core.called("repos.createBranch")[0])
		Expect(created["base"]).To(Equal("release"))
		Expect(created["branch"]).To(Equal("feat/login"))
		for _, method := range []string{"overlays.create", "overlays.activate", "overlays.startTemporary"} {
			Expect(core.called(method)).To(BeEmpty())
		}
	})
})
