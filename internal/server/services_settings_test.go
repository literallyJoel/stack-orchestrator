package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Settings service", func() {
	ginkgo.It("returns profile lists for every stack", func() {
		t := ginkgo.GinkgoTB()
		app, root := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.Stacks = []config.Stack{{ID: "legacy"}, {ID: "current", Profiles: []string{"worker"}}}
			return nil
		})).To(Succeed())
		view, err := (&SettingsService{d: &Deps{AppDir: app}}).Get()
		Expect(err).NotTo(HaveOccurred())
		Expect(view.Stacks).To(HaveLen(2))
		if profiles := view.Stacks[0].Profiles; profiles == nil || len(profiles) != 0 {
			ginkgo.Fail(fmt.Sprintf("missing profiles should be an empty list, got %#v", profiles))
		}
		Expect(slices.Equal(view.Stacks[1].Profiles, []string{"worker"})).To(BeTrue())
	})

	ginkgo.It("creates distinct stacks and edits by ID", func() {
		t := ginkgo.GinkgoTB()
		fakeDocker(t)
		app, root := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		file := filepath.Join(root, "compose.yaml")
		Expect(os.WriteFile(file, []byte("services: {}\n"), 0o600)).To(Succeed())
		service := SettingsService{d: &Deps{AppDir: app}}
		save := func(name, project string) error {
			return service.SaveStack(config.Stack{Name: name, ProjectName: project, ComposeFiles: []string{file}})
		}
		for _, name := range []string{"Store API", "Store-API", "配達", "東京"} {
			Expect(save(name, "isolated")).To(Succeed())
		}
		Expect(save(" store api ", "other")).To(HaveOccurred(), "accepted a duplicate stack name")
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Stacks).To(HaveLen(4))
		for _, stack := range set.Stacks {
			Expect(stack.ID).NotTo(BeEmpty())
			Expect(stack.ProjectName).To(Equal("isolated"))
		}
		first, err := set.FindStack(set.ActiveStackID)
		Expect(err).NotTo(HaveOccurred())
		Expect(first.Name).To(Equal("Store API"))
		first.Name = "Store-API"
		Expect(service.SaveStack(first)).To(HaveOccurred(), "renamed over another stack")
		first.Name = "Renamed"
		Expect(service.SaveStack(first)).To(Succeed())
		Expect(save("Store API", "replacement")).To(Succeed())
		set, err = config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Stacks).To(HaveLen(5))
		Expect(set.ActiveStackID).To(Equal(first.ID))
		Expect(set.Stacks[0].Name).To(Equal("Renamed"))
	})
})
