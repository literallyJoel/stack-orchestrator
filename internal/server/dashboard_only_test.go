package server

import (
	"github.com/literallyJoel/stack-orchestrator/internal/webaccess"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Dashboard-only access", func() {
	// This spec keeps the dashboard to metrics and status: no method of it may
	// read a log, a job's output or a file.
	ginkgo.It("excludes logs and job output", func() {
		for _, m := range webaccess.DashboardMethods {
			for _, word := range []string{"Log", "Output", "Tail", "Files", "Settings", "Checkout"} {
				Expect(m).NotTo(ContainSubstring(word))
			}
			// Every method the dashboard may call only reads.
			Expect(readMethods.allows(m)).To(BeTrue())
		}
		Expect(webaccess.DashboardMethods).NotTo(ContainElement("JobService.Output"), "job output is on the dashboard")
	})
})
