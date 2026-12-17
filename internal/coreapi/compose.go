package coreapi

import (
	"context"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// ComposeAPI serves the compose primitives a swap strategy replaces a
// service's containers with, which need the compose capability, and swap
// reports. Each primitive acts on a stack's own containers and writes its
// output into a running job.
type ComposeAPI struct {
	api *API
	// project returns the stack's compose project as it runs now.
	project func(ctx context.Context, stackID string) (compose.Project, error)
	// report runs the gates at a swap point the plugin reached in the swap it
	// runs in the job.
	report func(plugin, job, point string) error
}

// NewCompose returns the compose API, which checks capabilities and writes
// into jobs with api.
func NewCompose(api *API, project func(context.Context, string) (compose.Project, error), report func(plugin, job, point string) error) *ComposeAPI {
	return &ComposeAPI{api: api, project: project, report: report}
}

func (c *ComposeAPI) Register(srv *rpc.Server) {
	srv.Handle("compose.startAlongside", c.startAlongside)
	srv.Handle("compose.waitHealthy", c.waitHealthy)
	srv.Handle("compose.stopContainers", c.stopContainers)
	srv.Handle("compose.runOneOff", c.runOneOff)
	srv.Handle("swap.report", c.swapReport)
}

// prepare checks the caller may use the primitives and returns the stack's
// project.
func (c *ComposeAPI) prepare(ctx context.Context, stackID string) (compose.Project, error) {
	if _, err := c.api.requireCapability(ctx, "compose"); err != nil {
		return compose.Project{}, err
	}
	return c.project(ctx, stackID)
}

// withJob runs fn inside the job with the stack's project.
func (c *ComposeAPI) withJob(ctx context.Context, stackID, job string, fn func(context.Context, compose.Project, func(string)) error) error {
	project, err := c.prepare(ctx, stackID)
	if err != nil {
		return err
	}
	return c.api.runInJob(ctx, job, func(ctx context.Context, log func(string)) error {
		return fn(ctx, project, log)
	})
}

func (c *ComposeAPI) startAlongside(ctx context.Context, stackID, service, job string) (compose.Alongside, error) {
	var out compose.Alongside
	err := c.withJob(ctx, stackID, job, func(ctx context.Context, project compose.Project, log func(string)) (err error) {
		out, err = compose.StartAlongside(ctx, project, service, log)
		return err
	})
	return out, err
}

func (c *ComposeAPI) waitHealthy(ctx context.Context, stackID string, containers []string, timeoutSeconds int) error {
	project, err := c.prepare(ctx, stackID)
	if err != nil {
		return err
	}
	return compose.WaitHealthy(ctx, project, containers, time.Duration(timeoutSeconds)*time.Second)
}

func (c *ComposeAPI) stopContainers(ctx context.Context, stackID string, containers []string, job string) error {
	return c.withJob(ctx, stackID, job, func(ctx context.Context, project compose.Project, log func(string)) error {
		return compose.StopContainers(ctx, project, containers, log)
	})
}

func (c *ComposeAPI) runOneOff(ctx context.Context, stackID, service string, command []string, job string) error {
	return c.withJob(ctx, stackID, job, func(ctx context.Context, project compose.Project, log func(string)) error {
		return compose.RunOneOff(project, service, command)(ctx, log)
	})
}

func (c *ComposeAPI) swapReport(ctx context.Context, job, point string) error {
	return c.report(identity.CallerFrom(ctx).PluginID(), job, point)
}
