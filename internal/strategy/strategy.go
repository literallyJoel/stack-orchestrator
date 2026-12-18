// Package strategy runs swap strategies: plugins that replace a service's
// containers in place of the core's own recreate, reporting the phases of the
// swap so the gates at each can run (docs/plugins/core-api.md, "Swap
// strategies").
package strategy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// Point is the core's exclusive extension point that strategy plugins
// contribute. The user picks one per service in the stack's settings; a
// service with none is recreated, as compose up does.
const Point = "core.swapStrategy"

// Request is what a strategy's Swap is called with.
type Request struct {
	Stack   gates.StackRef `json:"stack"`
	Service string         `json:"service"`
	// Job is the running job of the operation, which the strategy writes its
	// output into and names when it reports a phase.
	Job string `json:"job"`
}

// Choice is a strategy the user could pick for a service.
type Choice struct {
	Plugin string `json:"plugin"`
	Name   string `json:"name"`
	// Missing is what the service lacks for the strategy, which is offered
	// only when this is empty.
	Missing []string `json:"missing"`
}

// Choices returns the strategies of the running plugins, as plugins.Contributors
// lists them, with what the service lacks for each.
func Choices(plugins gates.Plugins, service compose.Service) ([]Choice, error) {
	ids, err := plugins.Contributors(Point)
	if err != nil {
		return nil, err
	}
	out := []Choice{}
	for _, m := range plugins.RunningManifests() {
		if !slices.Contains(ids, m.ID) {
			continue
		}
		c := Choice{Plugin: m.ID, Name: m.Name, Missing: []string{}}
		if m.Strategy != nil {
			c.Name, c.Missing = m.Strategy.Name, Missing(m.Strategy.Requires, service)
		}
		out = append(out, c)
	}
	return out, nil
}

// Missing lists what the service's compose configuration lacks for the
// requirements, in words for the user.
func Missing(req manifest.Requirements, service compose.Service) []string {
	missing := []string{}
	if req.Healthcheck && !service.Healthcheck {
		missing = append(missing, "a health check")
	}
	if _, ok := service.Labels[req.Label]; req.Label != "" && !ok {
		missing = append(missing, "the label "+req.Label)
	}
	return missing
}

// Unavailable says, for each service of the stack with a picked strategy whose
// plugin is not running or does not support the core's version of the point,
// why it cannot be swapped.
func Unavailable(plugins gates.Plugins, stack config.Stack) (map[string]string, error) {
	ids, err := plugins.Contributors(Point)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for service, plugin := range stack.Strategies {
		if !slices.Contains(ids, plugin) {
			out[service] = fmt.Sprintf("%s's swap strategy, from the %s plugin, is not running or does not support this version of the app", service, plugin)
		}
	}
	return out, nil
}

// Swaps runs strategies' swaps, and the gates at the phases they report.
type Swaps struct {
	mu sync.Mutex
	// active are the swaps running, by the job they run in. A job swaps one
	// service at a time.
	active map[string]swap
}

type swap struct {
	plugin  string
	stack   config.Stack
	service string
	// ctx and log are the job's, which the gates at each phase run in.
	ctx  context.Context
	log  func(string)
	gate gates.Func
}

// Run swaps each service of picks, a service's strategy by plugin ID, with
// its strategy, from inside the job that runs the operation. A service with no
// running containers is left for the operation to start.
func (s *Swaps) Run(ctx context.Context, plugins gates.Plugins, project compose.Project, stack config.Stack, picks map[string]string, gate gates.Func, log func(string)) error {
	containers, err := compose.Status(ctx, project)
	if err != nil {
		return err
	}
	for _, service := range slices.Sorted(maps.Keys(picks)) {
		if !slices.ContainsFunc(containers, func(c compose.Container) bool {
			return c.Service == service && c.State == "running"
		}) {
			log(service + " is not running, so it starts as usual")
			continue
		}
		if err := s.Swap(ctx, plugins, stack, service, picks[service], gate, log); err != nil {
			return err
		}
	}
	return nil
}

// Swap calls the plugin's strategy to swap the service, from inside the job
// that runs the operation. gate runs the gates at each phase it reports.
func (s *Swaps) Swap(ctx context.Context, plugins gates.Plugins, stack config.Stack, service, plugin string, gate gates.Func, log func(string)) error {
	job := jobs.ID(ctx)
	arg, err := json.Marshal(Request{Stack: gates.StackRef{ID: stack.ID, Name: stack.Name}, Service: service, Job: job})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.active == nil {
		s.active = map[string]swap{}
	}
	s.active[job] = swap{plugin, stack, service, ctx, log, gate}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.active, job)
		s.mu.Unlock()
	}()
	log(fmt.Sprintf("Swapping %s with %s", service, plugin))
	if _, err := plugins.CallContributor(ctx, plugin, Point+".Swap", []json.RawMessage{arg}); err != nil {
		return fmt.Errorf("swap %s: %w", service, err)
	}
	return nil
}

// Report runs the gates at a swap point the plugin reached in the swap it runs
// in the job (core API swap.report). It fails with the reason when a gate
// refuses, and the strategy then stops the swap.
func (s *Swaps) Report(plugin, job, point string) error {
	s.mu.Lock()
	sw, ok := s.active[job]
	s.mu.Unlock()
	if !ok || sw.plugin != plugin {
		return &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s is not swapping a service in the job %s", plugin, job)}
	}
	if !gates.IsSwapPoint(point) {
		return fmt.Errorf("%s is not a swap point", point)
	}
	return sw.gate(sw.ctx, sw.stack, point, []string{sw.service}, sw.log)
}
