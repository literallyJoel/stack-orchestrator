package main

import (
	"context"
	"log/slog"
	"time"
)

// healthTimeout is how long a service's new containers have to become
// healthy before the swap gives up on them.
const healthTimeout = 5 * time.Minute

// swapRequest is what the core calls the strategy with
// (core-api.md, "Swap strategies").
type swapRequest struct {
	Stack struct {
		ID string `json:"id"`
	} `json:"stack"`
	Service string `json:"service"`
	Job     string `json:"job"`
}

// swap is the Blue-green strategy: it starts the service's new containers
// beside the old ones, and stops the old ones once the new are healthy, so a
// proxy that finds containers by label, such as Traefik, always has one to
// send requests to.
//
// Traefik sends requests to a container as soon as it is healthy, and a
// running container's labels cannot change, so the switch happens when the
// new containers become healthy. The gates before the switch, such as
// migrations, therefore run before they start: a refusal leaves the old
// containers serving and no new ones running.
func (s *Service) swap(ctx context.Context, req swapRequest) error {
	core, stack, job := s.p.Core, req.Stack.ID, req.Job
	if err := s.report(ctx, req, "swap.beforeSwitch"); err != nil {
		return err
	}
	alongside, err := core.StartAlongside(ctx, stack, req.Service, job)
	if err != nil {
		return err
	}
	if err := s.switchTo(ctx, req, alongside.New); err != nil {
		// The old containers never stopped, so stopping the new ones puts
		// the service back as it was.
		if err := s.cleanup(ctx, job, "remove failed replacement for "+req.Service, func(ctx context.Context, job string) error {
			return core.StopContainers(ctx, stack, alongside.New, job)
		}); err != nil {
			slog.Warn("The new containers could not be stopped", "service", req.Service, "err", err)
		}
		return err
	}
	// Traffic has moved, so the swap finishes even if a gate refuses now.
	refused := s.report(ctx, req, "swap.afterSwitch")
	if err := core.StopContainers(ctx, stack, alongside.Old, job); err != nil {
		return err
	}
	if refused != nil {
		return refused
	}
	return s.report(ctx, req, "swap.stopped")
}

// phaseEvent is the deploy.phase event's data (docs/deploy-phase.md).
type phaseEvent struct {
	Stack   string `json:"stack"`
	Job     string `json:"job"`
	Service string `json:"service"`
	Point   string `json:"point"`
	// Status is "running" while the point's gates run, then "passed" or
	// "refused".
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// report tells the core the swap reached point, and the apps what its gates
// answered, so a rollout can be followed live.
func (s *Service) report(ctx context.Context, req swapRequest, point string) error {
	e := phaseEvent{Stack: req.Stack.ID, Job: req.Job, Service: req.Service, Point: point, Status: "running"}
	s.emit(e)
	err := s.p.Core.ReportSwap(ctx, req.Job, point)
	e.Status = "passed"
	if err != nil {
		e.Status, e.Reason = "refused", err.Error()
	}
	s.emit(e)
	return err
}

func (s *Service) emit(e phaseEvent) {
	// The rollout does not depend on anyone watching it.
	if err := s.p.Emit("phase", e); err != nil {
		slog.Warn("The phase event could not be sent", "err", err)
	}
}

// switchTo waits for the new containers to become healthy, which is when the
// proxy starts sending them requests.
func (s *Service) switchTo(ctx context.Context, req swapRequest, containers []string) error {
	core := s.p.Core
	if err := s.report(ctx, req, "swap.started"); err != nil {
		return err
	}
	if err := core.WaitHealthy(ctx, req.Stack.ID, containers, healthTimeout); err != nil {
		return err
	}
	return s.report(ctx, req, "swap.healthy")
}
