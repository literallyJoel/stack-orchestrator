package host

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The fake plugin has gates at stack.beforeUp, where it writes into the job
// and runs its steps, swap.healthy, where it never answers, and
// swap.beforeSwitch, where it refuses.

func runningFake(t testing.TB) *harness {
	t.Helper()
	h := newHarness(t, "ok")
	h.Start()
	h.expect(t, Starting, Running)
	return h
}

func gatePlugin(id string, g manifest.Gate) *live {
	return &live{m: &manifest.Manifest{ID: id, Name: strings.ToUpper(id),
		Contributes: []manifest.Contribution{{Point: gates.Point, Version: "^0.1.0"}},
		Gates:       []manifest.Gate{g}}}
}

// runGate runs the gates at point for a stack with the service web, inside a
// job, and returns the job's output and how it ended.
func runGate(t testing.TB, h *harness, point string) (string, jobs.Info) {
	t.Helper()
	m := jobs.NewManager(nil)
	coreapi.New(m, h.settings, func() (string, error) { return h.appDir, nil }, func(string) error { return nil }, func(string, any) {}).Register(h.API())
	stack := config.Stack{ID: "dev", Name: "Dev"}
	info := m.Start("gates", func(ctx context.Context, log func(string)) error {
		return gates.Run(ctx, h, stack, point, []string{"web"}, log)
	})
	final, err := m.Wait(t.Context(), info.ID)
	Expect(err).NotTo(HaveOccurred())
	lines, _ := m.Output(info.ID)
	return strings.Join(lines, "\n"), final
}

var _ = ginkgo.Describe("Lifecycle gates", func() {
	ginkgo.It("limit access to the core’s own contribution points", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)

		if got, err := h.Contributors(gates.Point); err != nil || !slices.Equal(got, []string{"fake"}) {
			ginkgo.Fail(fmt.Sprintf("Contributors = %v, %v", got, err))
		}
		plugin := identity.WithCaller(ctx, identity.Plugin("fake"))
		if _, err := h.contributors(plugin, gates.Point); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("points.contributors of the core's point: %v", err))
		}
		if _, err := h.callContributor(plugin, "fake", gates.Point+".Run", nil); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("points.call of the core's point: %v", err))
		}
	})

	ginkgo.It("follow declared order unless the user overrides it", func() {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		h.setLive("aaa", gatePlugin("aaa", manifest.Gate{Point: gates.StackBeforeUp, After: []string{"fake"}}))
		h.setLive("zzz", gatePlugin("zzz", manifest.Gate{Point: gates.StackBeforeUp, Before: []string{"fake"}}))
		h.setLive("mmm", gatePlugin("mmm", manifest.Gate{Point: gates.StackBeforeUp}))
		h.setLive("elsewhere", gatePlugin("elsewhere", manifest.Gate{Point: gates.StackAfterUp}))
		// A gate that does not contribute core.gate takes no part.
		h.setLive("other", &live{m: &manifest.Manifest{ID: "other", Gates: []manifest.Gate{{Point: gates.StackBeforeUp}}}})

		order := func(override ...string) []string {
			t.Helper()
			got, err := gates.Order(h, gates.StackBeforeUp, override)
			Expect(err).NotTo(HaveOccurred())
			ids := make([]string, len(got))
			for i, g := range got {
				ids[i] = g.Plugin
			}
			return ids
		}
		if got := order(); !slices.Equal(got, []string{"mmm", "zzz", "fake", "aaa"}) {
			ginkgo.Fail(fmt.Sprintf("declared order = %v", got))
		}
		// The user's order comes first, and the others follow as declared.
		if got := order("aaa", "gone", "fake"); !slices.Equal(got, []string{"aaa", "fake", "mmm", "zzz"}) {
			ginkgo.Fail(fmt.Sprintf("overridden order = %v", got))
		}
	})

	ginkgo.It("stream gate output into the job", func() {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		out, job := runGate(t, h, gates.StackBeforeUp)
		Expect(job.Status).To(Equal(jobs.Succeeded))
		if want := "Gate stack.beforeUp: Fake\nchecked web\nFake ran its steps"; out != want {
			ginkgo.Fail(fmt.Sprintf("output = %q, want %q", out, want))
		}
	})

	ginkgo.It("stop the operation on refusal", func() {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		if out, job := runGate(t, h, gates.SwapBeforeSwitch); job.Status != jobs.Failed || job.Error != "Fake refused: not ready" {
			ginkgo.Fail(fmt.Sprintf("job = %+v\n%s", job, out))
		}
	})

	ginkgo.It("treat a timeout as a refusal", func() {
		t := ginkgo.GinkgoTB()
		h := runningFake(t)
		if out, job := runGate(t, h, gates.SwapHealthy); job.Status != jobs.Failed || job.Error != "Fake did not answer within 1s" {
			ginkgo.Fail(fmt.Sprintf("job = %+v\n%s", job, out))
		}
	})
})
