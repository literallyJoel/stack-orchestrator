package server

import (
	"encoding/json"
	"os"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Tag editing", func() {
	ginkgo.It("matches paths shown in the browser", func() {
		t := ginkgo.GinkgoTB()
		data, err := os.ReadFile("../config/testdata/tags.json")
		Expect(err).NotTo(HaveOccurred())
		var cases []struct{ Input, Want []string }
		Expect(json.Unmarshal(data, &cases)).To(Succeed())
		app, root := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		svc := &SettingsService{d: &Deps{AppDir: app}}
		for _, tc := range cases {
			for _, kind := range []string{"repos", "overlays"} {
				got, err := svc.SetTags(kind, "", "api", tc.Input)
				Expect(err).NotTo(HaveOccurred())
				paths, present := got["api"]
				Expect(present).To(Equal((len(tc.Want) > 0)))
				Expect(slices.Equal(paths, tc.Want)).To(BeTrue())
			}
		}
	})
})
