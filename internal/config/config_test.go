package config

import (
	"encoding/json"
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

	ginkgo.It("preserves references when editing a legacy stack with an empty ID", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		Expect(UpdateSettings(root, func(s *Settings) error {
			s.Stacks = []Stack{{Name: "配達"}, {ID: "stack", Name: "Other"}}
			s.ActiveOverlayID = "feature"
			s.PreviousRun = &PreviousRun{OverlayID: "before"}
			s.CheckTags = map[string]map[string][]string{"": {"test": {"fast"}}}
			return nil
		})).To(Succeed())
		set, err := LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.ActiveStackID).NotTo(BeEmpty())
		Expect(set.ActiveStackID).NotTo(Equal("stack"))
		id := set.ActiveStackID
		Expect(UpdateSettings(root, func(s *Settings) error {
			stack, err := s.FindStack(id)
			if err != nil {
				return err
			}
			stack.Name = "Delivery"
			s.PutStack(stack)
			return nil
		})).To(Succeed())
		set, err = LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Stacks).To(HaveLen(2))
		Expect(set.Stacks[0].ID).To(Equal(id))
		Expect(set.Stacks[0].Name).To(Equal("Delivery"))
		Expect(set.PreviousRun.StackID).To(Equal(id))
		Expect(set.CheckTags[id]["test"]).To(HaveLen(1))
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

	ginkgo.It("tracks switch history for the active stack", func() {
		set := Settings{ActiveStackID: "dev"}
		set.SetRunningOverlay(&Overlay{ID: "login"}, 100)
		if id, ok := set.Previous("dev"); !ok || id != "" {
			ginkgo.Fail(fmt.Sprintf("previous after leaving the main checkouts = %q, %v", id, ok))
		}
		set.SetRunningOverlay(&Overlay{ID: "billing"}, 200)
		if id, ok := set.Previous("dev"); !ok || id != "login" {
			ginkgo.Fail(fmt.Sprintf("previous after switching overlays = %q, %v", id, ok))
		}
		Expect(set.OverlayLastActive["login"]).To(BeNumerically("==", 200))
		Expect(set.OverlayLastActive["billing"]).To(BeNumerically("==", 200))
		if _, ok := set.Previous("other"); ok {
			ginkgo.Fail("another stack has nothing to return to")
		}
		set.SetRunningOverlay(&Overlay{ID: "billing"}, 300)
		if id, _ := set.Previous("dev"); id != "login" || set.OverlayLastActive["billing"] != 300 {
			ginkgo.Fail(fmt.Sprintf("reactivating changed the previous run to %q or kept the old time %v", id, set.OverlayLastActive))
		}
		set.RemoveOverlay("login")
		if _, ok := set.Previous("dev"); ok || set.OverlayLastActive["login"] != 0 {
			ginkgo.Fail("a deleted overlay is still offered or remembered")
		}
		set.SetRunningOverlay(nil, 400)
		if id, ok := set.Previous("dev"); !ok || id != "billing" || set.ActiveOverlayID != "" || set.ActiveOverlayRun != nil {
			ginkgo.Fail(fmt.Sprintf("unexpected return to main: %+v", set))
		}
	})

	ginkgo.It("preserves overlay annotations across reloads", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		annotations := map[string]json.RawMessage{"t3.thread": json.RawMessage(`{"threadId":"abc"}`)}
		err := UpdateSettings(root, func(set *Settings) error {
			set.PutOverlay(Overlay{ID: "feature", Annotations: annotations})
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		// Editing the overlay without touching its annotations keeps them.
		err = UpdateSettings(root, func(set *Settings) error {
			o, _ := set.LookupOverlay("feature")
			o.Env = map[string]string{"A": "1"}
			set.PutOverlay(o)
			return nil
		})
		Expect(err).NotTo(HaveOccurred())

		set, err := LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		o, _ := set.LookupOverlay("feature")
		// The settings file is indented, so compare the values, not their bytes.
		var thread map[string]string
		if err := json.Unmarshal(o.Annotations["t3.thread"], &thread); err != nil || thread["threadId"] != "abc" || len(o.Annotations) != 1 {
			ginkgo.Fail(fmt.Sprintf("annotations after reload = %s, %v", o.Annotations, err))
		}
	})
})
