package host

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/strategy"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The fake plugin's strategy, "Fake swap", needs a health check. When it
// swaps, it reports swap.started, then swap.beforeSwitch, where its own gate
// refuses.

var _ = ginkgo.Describe("Rollout strategies", func() {
	ginkgo.It("appear only when requirements are met", func() {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		for _, tt := range []struct {
			service compose.Service
			missing []string
		}{
			{compose.Service{Name: "web", Healthcheck: true}, []string{}},
			{compose.Service{Name: "db"}, []string{"a health check"}},
		} {
			choices, err := strategy.Choices(h, tt.service)
			Expect(err).NotTo(HaveOccurred())
			Expect(choices).To(HaveLen(1))
			Expect(choices[0].Plugin).To(Equal("fake"))
			Expect(choices[0].Name).To(Equal("Fake swap"))
			Expect(slices.Equal(choices[0].Missing, tt.missing)).To(BeTrue())
		}
	})

	ginkgo.It("stop when a reported phase fails its gate", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		m := jobs.NewManager(nil)
		api := coreapi.New(m, h.settings, func() (string, error) { return h.appDir, nil }, func(string) error { return nil }, func(string, any) {})
		api.Register(h.API())
		var swaps strategy.Swaps
		coreapi.NewCompose(api, nil, swaps.Report).Register(h.API())
		gate := func(ctx context.Context, stack config.Stack, point string, services []string, log func(string)) error {
			return gates.Run(ctx, h, stack, point, services, log)
		}

		info := m.Start("up", func(ctx context.Context, log func(string)) error {
			return swaps.Swap(ctx, h, config.Stack{ID: "dev", Name: "Dev"}, "web", "fake", gate, log)
		})
		job, err := m.Wait(specCtx, info.ID)
		Expect(err).NotTo(HaveOccurred())
		lines, _ := m.Output(info.ID)
		out := strings.Join(lines, "\n")
		Expect(job.Status).To(Equal(jobs.Failed))
		Expect(job.Error).To(Equal("swap web: stopped: Fake refused: not ready"))
		if want := "Swapping web with fake\nGate swap.beforeSwitch: Fake"; out != want {
			ginkgo.Fail(fmt.Sprintf("output = %q, want %q", out, want))
		}
		// Outside its swap, a plugin's report is refused.
		Expect(swaps.Report("fake", info.ID, gates.SwapStarted)).To(HaveOccurred(), "a report after the swap was accepted")
	})
})
