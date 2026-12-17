// Package gates runs plugins' gates: calls the core makes at set points of an
// operation on a stack, each of which may refuse it (docs/plugins/core-api.md,
// "Gates").
package gates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
)

// Point is the core's extension point that gate plugins contribute. Each
// manifest's gates section says at which of Points its gates run.
const Point = "core.gate"

const (
	StackBeforeUp         = "stack.beforeUp"
	StackAfterUp          = "stack.afterUp"
	OverlayBeforeActivate = "overlay.beforeActivate"
	OverlayAfterActivate  = "overlay.afterActivate"
	// A swap strategy reports these as it replaces a service's containers.
	SwapStarted      = "swap.started"
	SwapHealthy      = "swap.healthy"
	SwapBeforeSwitch = "swap.beforeSwitch"
	SwapAfterSwitch  = "swap.afterSwitch"
	SwapStopped      = "swap.stopped"
)

var swapPoints = []string{SwapStarted, SwapHealthy, SwapBeforeSwitch, SwapAfterSwitch, SwapStopped}

var Points = slices.Concat([]string{
	StackBeforeUp, StackAfterUp, OverlayBeforeActivate, OverlayAfterActivate,
}, swapPoints)

func IsSwapPoint(point string) bool {
	return slices.Contains(swapPoints, point)
}

// DefaultTimeout is how long a gate whose manifest sets none may take.
const DefaultTimeout = 10 * time.Minute

// Plugins reaches the running plugins: the plugin host.
type Plugins interface {
	RunningManifests() []*manifest.Manifest
	Contributors(point string) ([]string, error)
	CallContributor(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error)
}

// Gate is one plugin's gate at a point.
type Gate struct {
	Plugin  string        `json:"plugin"`
	Name    string        `json:"name"` // the plugin's name
	Timeout time.Duration `json:"-"`
}

// Request is what a gate is called with.
type Request struct {
	Point    string   `json:"point"`
	Stack    StackRef `json:"stack"`
	Services []string `json:"services"`
	// Job is the running job the gate writes its output into, with jobs.log.
	Job string `json:"job"`
}

type StackRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Result is a gate's answer: Outcome is "allowed", "ran" when it allowed the
// operation after running steps of its own, or "refused" with a Reason.
type Result struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

// Func runs the gates at a point, as Run does with the plugins already chosen.
type Func func(ctx context.Context, stack config.Stack, point string, services []string, log func(string)) error

// None runs no gates, for an operation that is not one the gates are for.
func None(context.Context, config.Stack, string, []string, func(string)) error { return nil }

// Order returns the gates at point in the order they run: first those the
// user's override names, in its order, then the others, each after the gates
// it declares it runs after and before those it declares it runs before.
// Gates whose declarations form a loop run in plugin ID order.
func Order(plugins Plugins, point string, override []string) ([]Gate, error) {
	ids, err := plugins.Contributors(Point)
	if err != nil {
		return nil, err
	}
	declared := map[string]manifest.Gate{}
	names := map[string]string{}
	for _, m := range plugins.RunningManifests() {
		i := slices.IndexFunc(m.Gates, func(g manifest.Gate) bool { return g.Point == point })
		if i >= 0 && slices.Contains(ids, m.ID) {
			declared[m.ID], names[m.ID] = m.Gates[i], m.Name
		}
	}
	runsAfter := map[string][]string{}
	for id, g := range declared {
		for _, other := range g.Before {
			runsAfter[other] = append(runsAfter[other], id)
		}
		runsAfter[id] = append(runsAfter[id], g.After...)
	}
	left := slices.Sorted(maps.Keys(declared))
	var order []string
	for _, id := range override {
		if i := slices.Index(left, id); i >= 0 {
			order = append(order, id)
			left = slices.Delete(left, i, i+1)
		}
	}
	for len(left) > 0 {
		i := max(0, slices.IndexFunc(left, func(id string) bool {
			return !slices.ContainsFunc(runsAfter[id], func(first string) bool { return slices.Contains(left, first) })
		}))
		order = append(order, left[i])
		left = slices.Delete(left, i, i+1)
	}
	out := make([]Gate, len(order))
	for i, id := range order {
		timeout := DefaultTimeout
		if s := declared[id].Timeout; s > 0 {
			timeout = time.Duration(s) * time.Second
		}
		out[i] = Gate{Plugin: id, Name: names[id], Timeout: timeout}
	}
	return out, nil
}

// Run calls the gates at point, in order, for an operation on the stack's
// services, from inside the job that runs the operation. It returns an error
// as soon as a gate refuses, fails or takes longer than its timeout, and the
// operation then stops.
func Run(ctx context.Context, plugins Plugins, stack config.Stack, point string, services []string, log func(string)) error {
	gates, err := Order(plugins, point, stack.GateOrder[point])
	if err != nil {
		return err
	}
	req := Request{Point: point, Stack: StackRef{ID: stack.ID, Name: stack.Name}, Services: services, Job: jobs.ID(ctx)}
	if req.Services == nil {
		req.Services = []string{}
	}
	arg, err := json.Marshal(req)
	if err != nil {
		return err
	}
	for _, g := range gates {
		log(fmt.Sprintf("Gate %s: %s", point, g.Name))
		if err := g.run(ctx, plugins, arg, log); err != nil {
			return err
		}
	}
	return nil
}

func (g Gate) run(ctx context.Context, plugins Plugins, arg json.RawMessage, log func(string)) error {
	callCtx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()
	out, err := plugins.CallContributor(callCtx, g.Plugin, Point+".Run", []json.RawMessage{arg})
	var res Result
	if err == nil {
		err = json.Unmarshal(out, &res)
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(callCtx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("%s did not answer within %s", g.Name, g.Timeout)
	case err != nil:
		return fmt.Errorf("%s failed: %w", g.Name, err)
	case res.Outcome == "allowed":
		log(g.Name + " allowed it")
	case res.Outcome == "ran":
		log(g.Name + " ran its steps")
	case res.Outcome == "refused":
		return fmt.Errorf("%s refused: %s", g.Name, res.Reason)
	default:
		return fmt.Errorf("%s gave no outcome", g.Name)
	}
	return nil
}
