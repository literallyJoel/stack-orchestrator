package config

import (
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Workspace configuration", func() {
	ginkgo.It("validates stack names, files and project names", func() {
		valid := Stack{Name: "Main", ComposeFiles: []string{"/stack/compose.yml"}, ProjectName: "main"}
		Expect(valid.Validate()).To(Succeed())
		cases := map[string]Stack{
			"no name":         {ComposeFiles: []string{"/a.yml"}, ProjectName: "x"},
			"no files":        {Name: "x", ProjectName: "x"},
			"relative file":   {Name: "x", ComposeFiles: []string{"compose.yml"}, ProjectName: "x"},
			"no project name": {Name: "x", ComposeFiles: []string{"/a.yml"}},
		}
		for name, st := range cases {
			Expect(st.Validate()).To(HaveOccurred(), "%s", name)
		}
	})

	ginkgo.It("round-trips the workspace location", func() {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		Expect(ReadWorkspace(app)).To(Equal(""))
		Expect(WriteWorkspace(app, "/work")).To(Succeed())
		Expect(ReadWorkspace(app)).To(Equal("/work"))
	})

	ginkgo.It("stores settings in the workspace", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		set, err := LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Stacks).To(BeEmpty())
		err = UpdateSettings(root, func(s *Settings) error {
			s.Stacks = append(s.Stacks, Stack{ID: "main", Name: "Main"})
			s.ActiveStackID = "main"
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		set, err = LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		if _, err := set.FindStack("main"); err != nil || set.ActiveStackID != "main" {
			ginkgo.Fail(fmt.Sprintf("settings not persisted: %+v", set))
		}
		Expect(set.FindStack("missing")).Error().To(HaveOccurred(), "expected an error for an unknown stack")
	})

	ginkgo.It("derives the same default project name as Compose", func() {
		cases := map[string][]string{
			"docker-development-environment": {"/Users/me/sr/docker-development-environment/docker-compose.yml"},
			"app":                            {"/work/App/compose.yml", "/work/other/override.yml"},
		}
		for want, files := range cases {
			Expect(DefaultProjectName(files)).To(Equal(want))
		}
		Expect(DefaultProjectName(nil)).To(Equal(""))
	})
})
