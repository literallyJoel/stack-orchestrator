package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Tag tools", func() {
	ginkgo.It("keep tags within their own scope", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		app := t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.PutStack(config.Stack{ID: "one"})
			s.PutStack(config.Stack{ID: "two"})
			s.ActiveStackID = "one"
			return nil
		})).To(Succeed())
		m := newAgentTools(&Deps{AppDir: app, Emit: func(string, any) {}}, nil)

		for _, kind := range []string{"repos", "overlays", "checks"} {
			_, err := callTool[any](t, m, "tags_set", map[string]any{"kind": kind, "id": "shared", "tags": []string{kind + " / Local", kind + "/Local"}})
			Expect(err).NotTo(HaveOccurred())
		}
		for _, kind := range []string{"repos", "overlays", "checks"} {
			got, err := callTool[map[string][]string](t, m, "tags_get", map[string]any{"kind": kind})
			want := map[string][]string{"shared": {kind + "/Local"}}
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(Equal(want))
		}
		got, err := callTool[map[string][]string](t, m, "tags_get", map[string]any{"kind": "checks", "stack": "two"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[string][]string{}))
		_, err = callTool[any](t, m, "tags_set", map[string]any{"kind": "checks", "id": "shared", "tags": []string{}})
		Expect(err).NotTo(HaveOccurred())
		got, err = callTool[map[string][]string](t, m, "tags_get", map[string]any{"kind": "checks"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(map[string][]string{}))
	})
})
