package coreapi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// composeCore is a core whose stack "dev" runs a docker that prints
// "migrated", with the plugin "deploy", which may use the compose primitives,
// and "bare", which may not. It returns the swap reports it receives.
func composeCore(t testing.TB) (*core, *[][3]string) {
	t.Helper()
	c := newCore(t)
	for id, caps := range map[string]string{"deploy": `["compose"]`, "bare": `[]`} {
		plugintest.Install(t, c.plugins, `{"id": "`+id+`", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": `+caps+`}`)
	}
	dir := t.TempDir()
	Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\necho migrated\n"), 0o700)).To(Succeed())
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	project := compose.Project{Name: "dev", Files: []string{filepath.Join(dir, "compose.yml")}}
	reports := &[][3]string{}
	NewCompose(New(c.jobs, c.settings, nil, nil, nil), func(_ context.Context, id string) (compose.Project, error) {
		return project, nil
	}, func(plugin, job, point string) error {
		*reports = append(*reports, [3]string{plugin, job, point})
		return nil
	}).Register(c.srv)
	return c, reports
}

var _ = ginkgo.Describe("Compose API", func() {
	ginkgo.It("streams operation output to the job", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, _ := composeCore(t)
		p, _ := c.plugin(t, "deploy")
		finish := make(chan struct{})
		job := c.jobs.Start("rollout", func(ctx context.Context, _ func(string)) error {
			<-finish
			return nil
		})
		Expect(p.Call(specCtx, "compose.runOneOff", nil, "dev", "web", []string{"migrate"}, job.ID)).To(Succeed())
		close(finish)
		c.wait(t, job.ID)
		if out, _ := c.jobs.Output(job.ID); !slices.Contains(out, "migrated") {
			ginkgo.Fail(fmt.Sprintf("job output = %q", out))
		}
		Expect(p.Call(specCtx, "compose.runOneOff", nil, "dev", "web", []string{"migrate"}, job.ID)).To(HaveOccurred(), "ran into a job that has finished")
	})

	ginkgo.It("requires the Compose capability for container access", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c, reports := composeCore(t)
		p, _ := c.plugin(t, "bare")
		if err := p.Call(ctx, "compose.stopContainers", nil, "dev", []string{"abc"}, "job"); code(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("stopContainers: %v", err))
		}
		// Any plugin may report a phase; the core checks it is the one swapping.
		if err := p.Call(ctx, "swap.report", nil, "job", "swap.started"); err != nil || len(*reports) != 1 || (*reports)[0] != [3]string{"bare", "job", "swap.started"} {
			ginkgo.Fail(fmt.Sprintf("swap.report = %v, reports %v", err, *reports))
		}
	})
})
