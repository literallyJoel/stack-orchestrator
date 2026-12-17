package coreapi

import (
	"context"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// blockingStacks is a server whose stack start runs until it is cancelled,
// and reports the job it ran in.
type blockingStacks struct {
	Stacks
	started chan string
}

func (b blockingStacks) Up(ctx context.Context, _ string, log func(string)) error {
	log("starting")
	b.started <- jobs.ID(ctx)
	<-ctx.Done()
	return ctx.Err()
}

var _ = ginkgo.Describe("Stack API", func() {
	ginkgo.It("runs a stack start inside the plugin job and stops with it", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		plugintest.Install(t, c.plugins, `{"id": "deploy", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": ["stacks"]}`)
		stacks := blockingStacks{started: make(chan string, 1)}
		NewStacks(New(c.jobs, c.settings, nil, nil, nil), stacks).Register(c.srv)
		p, _ := c.plugin(t, "deploy")
		job := c.jobs.Start("rollout", func(ctx context.Context, _ func(string)) error {
			<-ctx.Done()
			return ctx.Err()
		})

		done := make(chan error, 1)
		go func() { done <- p.Call(specCtx, "stacks.upInJob", nil, "prod", job.ID) }()
		Expect(<-stacks.started).To(Equal(job.ID))
		Expect(c.jobs.Cancel(job.ID)).To(Succeed())
		Expect(<-done).To(HaveOccurred(), "stacks.upInJob succeeded after its job was cancelled")
		if out, _ := c.jobs.Output(job.ID); len(out) != 1 || out[0] != "starting" {
			ginkgo.Fail(fmt.Sprintf("job output = %q", out))
		}
	})

	ginkgo.It("requires the stacks capability to start a stack", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := newCore(t)
		plugintest.Install(t, c.plugins, `{"id": "bare", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}}`)
		NewStacks(New(c.jobs, c.settings, nil, nil, nil), blockingStacks{}).Register(c.srv)
		p, _ := c.plugin(t, "bare")
		if err := p.Call(ctx, "stacks.upInJob", nil, "prod", "job"); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("stacks.upInJob: %v", err))
		}
	})
})
