package server

import (
	"context"
	"errors"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
)

var errRuntimeBusy = errors.New("another stack or checkout operation is in progress")

type overlayScope struct{ workspace, stack string }
type overlayOperations struct {
	mu       sync.RWMutex
	previous map[overlayScope]string
}
type overlaySwitch struct {
	to             string
	agent, restore bool
}

type overlayJob struct {
	title, success string
	run            jobs.Func
}

func (o *overlayOperations) reserve() (func(), error) {
	if !o.mu.TryLock() {
		return nil, errRuntimeBusy
	}
	return o.mu.Unlock, nil
}

func (o *overlayOperations) change(fn func() error) error {
	release, err := o.reserve()
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

func (d *Deps) startOverlayJob(plan func() (overlayJob, error)) (jobs.Info, error) {
	release, err := d.overlays.reserve()
	if err != nil {
		return jobs.Info{}, err
	}
	return d.startReservedJob(plan, release)
}

// Runtime jobs can run together. Changing the overlay or its configured inputs
// requires exclusive ownership until Compose or Git finishes.
func (d *Deps) startRuntimeJob(plan func() (overlayJob, error)) (jobs.Info, error) {
	if !d.overlays.mu.TryRLock() {
		return jobs.Info{}, errRuntimeBusy
	}
	return d.startReservedJob(plan, d.overlays.mu.RUnlock)
}

func (d *Deps) startReservedJob(plan func() (overlayJob, error), release func()) (jobs.Info, error) {
	job, err := plan()
	if err != nil {
		release()
		return jobs.Info{}, err
	}
	run := func(ctx context.Context, log func(string)) error {
		defer release()
		return job.run(ctx, log)
	}
	if job.success == "" {
		return d.Jobs.Start(job.title, run), nil
	}
	return d.startNotified(job.title, job.success, run), nil
}

func (s *OverlayService) switchOverlay(change overlaySwitch) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) { return s.planSwitch(change) })
}

func (s *OverlayService) planSwitch(change overlaySwitch) (overlayJob, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return overlayJob{}, err
	}
	scope := overlayScope{root, set.ActiveStackID}
	switches := &s.d.overlays
	if change.restore {
		var ok bool
		change.to, ok = switches.previous[scope]
		if !ok {
			return overlayJob{}, errors.New("no previous agent overlay switch for this stack")
		}
	}
	previous, err := set.ActiveOverlay(scope.stack)
	if err != nil {
		return overlayJob{}, err
	}
	stack, err := set.FindStack(scope.stack)
	if err != nil {
		return overlayJob{}, errors.New("choose a stack before switching overlays")
	}
	var next config.Overlay
	var title, success string
	if change.to == "" {
		if previous == nil {
			return overlayJob{}, errors.New("no overlay is active")
		}
		title, success = "deactivate "+previous.ID, "Overlay deactivated"
	} else {
		next, err = set.FindOverlay(change.to)
		if err != nil {
			return overlayJob{}, err
		}
		title, success = "activate "+next.ID, "Overlay activated"
	}
	return overlayJob{title, success, func(ctx context.Context, log func(string)) error {
		target, err := s.recordReturn(root, previous, next)
		if err != nil {
			return err
		}
		run := s.switchFunc(root, stack, previous, target)
		if err := run(ctx, log); err != nil {
			return err
		}
		s.noteSwitch(scope.stack, previous, target, change.to)
		// Moving off a temporary overlay ends it, unless that would lose work.
		if previous != nil && previous.Temporary != nil && previous.ID != change.to {
			s.retireAfterSwitch(ctx, root, *previous, log)
		}
		if change.agent {
			if switches.previous == nil {
				switches.previous = make(map[overlayScope]string)
			}
			switches.previous[scope] = set.ActiveOverlayID
		}
		return nil
	}}, nil
}

// Both explicit switches and ending a temporary overlay can return to the
// main checkouts. In that case previous is the overlay to deactivate.
func (s *OverlayService) switchFunc(root string, stack config.Stack, previous *config.Overlay, target config.Overlay) jobs.Func {
	var run jobs.Func
	if target.ID == "" {
		run = overlay.Deactivate(root, stack, *previous, s.d.runGates)
	} else {
		run = overlay.Activate(root, stack, target, previous, s.d.runGates)
	}
	return func(ctx context.Context, log func(string)) error {
		// An after-activation gate can fail after the stack has switched.
		err := run(ctx, log)
		s.d.approvals.Invalidate()
		s.d.emit(ConfigChangedEvent, true)
		return err
	}
}

// noteSwitch adds the switch to the dashboard's timeline: onto an overlay, onto
// a temporary one, or back to the main checkouts.
func (s *OverlayService) noteSwitch(stackID string, from *config.Overlay, to config.Overlay, toID string) {
	it := activity.Item{Stack: stackID, Kind: activity.OverlaySwitched, Overlay: toID}
	switch {
	case toID == "":
		it.Message = "Went back to the main checkouts"
		if from != nil {
			it.Overlay = from.ID
		}
	case to.Temporary != nil:
		it.Kind, it.Message = activity.TemporaryStarted, "Started temporary overlay "+toID
	default:
		it.Message = "Switched to overlay " + toID
	}
	// Snapshot the branches before a later edit or a temporary overlay's
	// removal changes what the same overlay ID means.
	if toID != "" {
		it.Branches = make(map[string]string, len(to.Repos))
		for _, repo := range to.Repos {
			it.Branches[repo.Repo] = repo.Branch
		}
	}
	s.d.note(it)
}
