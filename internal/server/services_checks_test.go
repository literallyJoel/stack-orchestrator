package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Editing checks", func() {
	ginkgo.It("preserves commands saved by another editor", func() {
		t := ginkgo.GinkgoTB()
		app, root := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.PutStack(config.Stack{ID: "studio"})
			return nil
		})).To(Succeed())
		svc := &StackService{d: &Deps{AppDir: app}}
		initial := []config.Check{{ID: "env", Name: "Environment", Run: "test -e ready", Fixes: []config.CheckFix{}}}
		Expect(svc.EditChecks("studio", []config.Check{}, initial)).To(Succeed())
		Expect(svc.EditChecks("studio", nil, nil)).To(HaveOccurred(), "an editor opened on an empty list erased a new check")

		updated := []config.Check{initial[0]}
		updated[0].Fixes = []config.CheckFix{{ID: "prepare", Label: "Prepare", Run: "touch ready"}}
		Expect(svc.EditChecks("studio", initial, updated)).To(Succeed())
		replacement := []config.Check{updated[0]}
		replacement[0].Fixes = []config.CheckFix{{ID: "prepare", Label: "Prepare", Run: "cp example ready"}}
		Expect(svc.SetChecks("studio", replacement)).To(Succeed())
		Expect(svc.EditChecks("studio", updated, nil)).To(HaveOccurred(), "a change to just the repair command went unnoticed")
		settings, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		stack, err := settings.FindStack("studio")
		Expect(err).NotTo(HaveOccurred())
		Expect(stack.Checks).To(HaveLen(1))
		Expect(stack.Checks[0].Fixes).To(HaveLen(1))
		Expect(stack.Checks[0].Fixes[0].Run).To(Equal("cp example ready"))
	})
})
