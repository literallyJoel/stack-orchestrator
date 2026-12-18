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

	ginkgo.It("scopes check tags to the active stack and removes empty groups", func() {
		t := ginkgo.GinkgoTB()
		app, root := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.ActiveStackID = "shop"
			s.PutStack(config.Stack{ID: "shop"})
			s.PutStack(config.Stack{ID: "admin"})
			return nil
		})).To(Succeed())
		svc := &SettingsService{d: &Deps{AppDir: app}}
		for _, id := range []string{"shop", "admin"} {
			Expect(svc.SetTags("checks", id, "database", []string{id})).Error().NotTo(HaveOccurred())
		}
		Expect(svc.SetTags("checks", "", "database", nil)).Error().NotTo(HaveOccurred())
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.CheckTags).To(HaveLen(1))
		Expect(slices.Equal(set.CheckTags["admin"]["database"], []string{"admin"})).To(BeTrue())
	})

	ginkgo.Context("preserves changes made by other clients", func() {
		for _, kind := range []string{"services", "checks", "repos", "overlays"} {
			ginkgo.It(kind, func() {
				t := ginkgo.GinkgoTB()
				app, root := t.TempDir(), t.TempDir()
				Expect(config.WriteWorkspace(app, root)).To(Succeed())
				Expect(config.UpdateSettings(root, func(s *config.Settings) error {
					s.PutStack(config.Stack{ID: "shop"})
					return nil
				})).To(Succeed())
				deps := &Deps{AppDir: app}
				settings := &SettingsService{d: deps}
				stacks := &StackService{d: deps}

				save := func(edit config.TagEdit) {
					t.Helper()
					var err error
					if kind == "services" {
						_, err = stacks.EditServiceTags("shop", "api", edit)
					} else {
						_, err = settings.EditTags(kind, "shop", "api", edit)
					}
					Expect(err).NotTo(HaveOccurred())
				}
				save(config.TagEdit{Add: []string{"Old", "Team/Shop"}})
				save(config.TagEdit{Remove: []string{"Old"}, Add: []string{"New"}})
				save(config.TagEdit{Remove: []string{" Team / Shop "}, Add: []string{"QA", " New "}})
				s, err := config.LoadSettings(root)
				Expect(err).NotTo(HaveOccurred())
				tags := s.Stacks[0].ServiceTags
				if kind != "services" {
					tags, err = s.Tags(kind, "shop")
					Expect(err).NotTo(HaveOccurred())
				}
				Expect(slices.Equal(tags["api"], []string{"New", "QA"})).To(BeTrue())
			})
		}
	})
})
