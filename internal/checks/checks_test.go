package checks

import (
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Diagnostic fixes", func() {
	ginkgo.It("preserve the original report", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		manager := jobs.NewManager(nil)
		checks := New(manager)
		target := Target{Workspace: "workspace", Stack: "dev", Dir: t.TempDir(), Checks: []config.Check{{ID: "file", Name: "File exists", Run: "test -f ready", Fixes: []config.CheckFix{{ID: "create", Label: "Create it", Run: "touch ready"}}}}}
		probe, err := checks.Run(target)
		Expect(err).NotTo(HaveOccurred())
		if _, err = manager.Wait(ctx, probe.ID); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		fix, err := checks.Fix(target, "file", probe.ID, "")
		Expect(err).NotTo(HaveOccurred())
		if _, err = manager.Wait(ctx, fix.ID); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		for id, want := range map[string]Status{probe.ID: Failed, fix.ID: Passed} {
			report, err := checks.ReportForJob(id)
			Expect(err).NotTo(HaveOccurred())
			Expect(report.Job).NotTo(BeNil())
			Expect(report.Job.ID).To(Equal(id))
			Expect(report.Findings).To(HaveLen(1))
			Expect(report.Findings[0].Status).To(Equal(want))
		}
	})

	ginkgo.It("require a current report and an explicit choice", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		manager := jobs.NewManager(nil)
		checks := New(manager)
		target := Target{Workspace: "workspace", Stack: "dev", Dir: t.TempDir(), Checks: []config.Check{{
			ID: "file", Name: "File exists", Run: "test -f ready",
			Fixes: []config.CheckFix{{ID: "create", Label: "Create", Run: "touch ready"}, {ID: "copy", Label: "Copy", Run: "cp sample ready"}},
		}}}
		probe, err := checks.Run(target)
		Expect(err).NotTo(HaveOccurred())
		Expect(manager.Wait(ctx, probe.ID)).Error().NotTo(HaveOccurred())
		changed := target
		changed.Dir = t.TempDir()
		Expect(checks.Fix(changed, "file", probe.ID, "create")).Error().To(HaveOccurred(), "accepted report for another checkout")
		Expect(checks.Fix(target, "file", probe.ID, "")).Error().To(HaveOccurred(), "selected a repair without a choice")
		Expect(checks.Fix(target, "file", "other", "create")).Error().To(HaveOccurred(), "accepted stale report")
		fix, err := checks.Fix(target, "file", probe.ID, "create")
		Expect(err).NotTo(HaveOccurred())
		Expect(manager.Wait(ctx, fix.ID)).Error().NotTo(HaveOccurred())
		Expect(checks.Report(target).Findings[0].Status).To(Equal(Passed))
	})
})
