package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/internal/stackstate"
)

const (
	// previousTag is the tag the images a stack ran before its latest rollout
	// or rollback keep, so Docker does not remove them and Rollback can go
	// back to them.
	previousTag = "deploy-previous"
	// pendingTag keeps the images a stack runs while a rollout or rollback
	// replaces them, since Docker drops an image once nothing names it, even
	// while a container still runs it. They move to previousTag only if it
	// succeeds.
	pendingTag = "deploy-pending"
	// stepPoint is the extension point other plugins add rollout steps with
	// (docs/deploy-step.md).
	stepPoint = "deploy.step"
)

const (
	running   = "running"
	succeeded = "succeeded"
	failed    = "failed"
	cancelled = "cancelled"
)

type Service struct {
	p       *pluginsdk.Plugin
	history *history

	mu sync.Mutex
	// running are the rollouts and rollbacks in progress, by stack. A stack
	// has one at a time.
	running map[string]Rollout
}

type Rollout struct {
	Stack string `json:"stack"`
	// Kind is "rollout" or "rollback".
	Kind string `json:"kind"`
	// Ref is the git ref rolled out. For a rollback it is the ref of the
	// rollout whose images it went back to, when there was one.
	Ref string `json:"ref,omitempty"`
	// Commits is the commit each of the stack's repos was at, by repo.
	Commits map[string]string `json:"commits,omitempty"`
	Job     string            `json:"job"`
	// Status is "running", "succeeded", "cancelled" or "failed".
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	// EndedAt is the zero time while it runs.
	EndedAt time.Time `json:"endedAt"`
	// Previous are the images the stack's services ran before, by service,
	// which a rollback goes back to.
	Previous map[string]string `json:"previous,omitempty"`
}

// Status is where a stack's deployment stands.
type Status struct {
	// Current is the latest successful rollout or rollback, even if the
	// stack has since stopped.
	Current *Rollout `json:"current"`
	// Running is the rollout or rollback in progress.
	Running *Rollout `json:"running"`
}

// Rollout fetches the stack's repos, checks out ref, builds the stack and
// starts it with its swap strategies, keeping the images it ran before
// tagged. It returns once the rollout has finished, which goes on if the
// caller stops waiting.
func (s *Service) Rollout(ctx context.Context, stack, ref string) (Rollout, error) {
	return s.run(ctx, Rollout{Stack: stack, Kind: "rollout", Ref: ref}, "roll out "+stack+" to "+ref)
}

// A second rollback restores the images that ran before the first.
func (s *Service) Rollback(ctx context.Context, stack string) (Rollout, error) {
	return s.run(ctx, Rollout{Stack: stack, Kind: "rollback"}, "roll back "+stack)
}

func (s *Service) deploy(ctx context.Context, r *Rollout, restore map[string]string) error {
	core := s.p.Core
	if r.Kind == "rollout" {
		commits, err := core.Checkout(ctx, r.Stack, r.Ref, r.Job)
		if err != nil {
			return err
		}
		r.Commits = commits
		if err := s.step(ctx, "beforeBuild", *r); err != nil {
			return err
		}
	}
	previous, err := core.Images(ctx, r.Stack)
	if err != nil {
		return err
	}
	if err := core.TagImages(ctx, r.Stack, previous, pendingTag, r.Job); err != nil {
		return err
	}
	if r.Kind == "rollback" {
		err = core.TagImages(ctx, r.Stack, restore, "", r.Job)
	} else {
		err = core.Build(ctx, r.Stack, r.Job)
	}
	if err == nil {
		err = core.Up(ctx, r.Stack, r.Job)
	}
	if err != nil {
		// Either preparation can replace only some tags before failing. A
		// later start must still pick up the images that are running now.
		return errors.Join(err, s.cleanup(ctx, r.Job, "restore images for "+r.Stack, func(ctx context.Context, job string) error {
			return core.TagImages(ctx, r.Stack, previous, "", job)
		}))
	}
	if err := core.TagImages(ctx, r.Stack, previous, previousTag, r.Job); err != nil {
		return err
	}
	r.Previous = previous
	// The stack already runs its new images, so a failing step is only
	// reported.
	if err := s.step(ctx, "afterRollout", *r); err != nil {
		s.p.Core.LogTo(r.Job)(err.Error())
	}
	return nil
}

// Cleanup still needs a running job after cancellation. Keep it in the
// original job whenever possible, and never retry a Docker error.
func (s *Service) cleanup(ctx context.Context, job, title string, run func(context.Context, string) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	err := run(ctx, job)
	if err == nil {
		return nil
	}
	core := s.p.Core
	if !s.wasCancelled(ctx, job) {
		return err
	}
	cleanup, err := core.StartJob(ctx, title)
	if err != nil {
		return err
	}
	err = run(ctx, cleanup.ID)
	var failure string
	if err != nil {
		failure = err.Error()
	}
	_, finishErr := core.FinishJob(ctx, cleanup.ID, failure)
	return errors.Join(err, finishErr)
}

// The host owns cancellation. A cancelled operation can return a wrapped
// Compose or gate error, and a caller disconnecting only stops its own wait.
func (s *Service) wasCancelled(ctx context.Context, id string) bool {
	var jobs []pluginsdk.Job
	return s.p.Core.Call(ctx, "jobs.list", &jobs, map[string]any{}) == nil &&
		slices.ContainsFunc(jobs, func(j pluginsdk.Job) bool {
			return j.ID == id && j.Status == cancelled
		})
}

func (s *Service) Status(stack string) (Status, error) {
	status, _, err := s.snapshot(stack)
	return status, err
}

// Read both under the same lock. A rollout can move from running to history
// between separate reads, leaving a gap or a duplicate on the timeline.
func (s *Service) snapshot(stack string) (Status, attempts, error) {
	key, err := stackstate.Current(s.p.AppDir(), stack)
	if err != nil {
		return Status{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.history.read()
	if err != nil {
		return Status{}, nil, err
	}
	return s.status(key, all[key]), all[key], nil
}

// status is called with mu held so the running job and history agree.
func (s *Service) status(key string, past attempts) Status {
	current, _ := past.successes()
	st := Status{Current: current}
	if r, ok := s.running[key]; ok {
		st.Running = &r
	}
	return st
}

// StackDeployments is one stack's deployment: where it stands and its history.
type StackDeployments struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Status  Status    `json:"status"`
	History []Rollout `json:"history"`
}

// Overview lists every stack of the workspace with its deployment, for the
// Deployments page.
func (s *Service) Overview(ctx context.Context) ([]StackDeployments, error) {
	var workspace struct {
		Root   string `json:"workspaceRoot"`
		Stacks []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"stacks"`
	}
	if err := s.p.Core.Call(ctx, "workspace.describe", &workspace, map[string]any{}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.history.read()
	if err != nil {
		return nil, err
	}
	out := make([]StackDeployments, 0, len(workspace.Stacks))
	for _, st := range workspace.Stacks {
		key := stackstate.Key(workspace.Root, st.ID)
		past := all[key]
		out = append(out, StackDeployments{ID: st.ID, Name: st.Name, Status: s.status(key, past), History: past.list()})
	}
	return out, nil
}

// History lists the stack's finished rollouts and rollbacks, newest first.
func (s *Service) History(stack string) ([]Rollout, error) {
	_, past, err := s.snapshot(stack)
	return past.list(), err
}

type rolloutInput struct {
	Stack string `json:"stack"`
	Ref   string `json:"ref"`
}

func (s *Service) rolloutTool(ctx context.Context, in rolloutInput) (Rollout, error) {
	return s.Rollout(ctx, in.Stack, in.Ref)
}

// Select rollback images and admit the job under the same lock. A rollout
// completing between those steps would make the saved images stale.
func (s *Service) begin(ctx context.Context, r *Rollout, key, title string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.running[key]; busy {
		return nil, fmt.Errorf("%s is already rolling out or back", r.Stack)
	}
	var restore map[string]string
	if r.Kind == "rollback" {
		all, err := s.history.read()
		if err != nil {
			return nil, err
		}
		current, previous := all[key].successes()
		if current == nil || len(current.Previous) == 0 {
			return nil, fmt.Errorf("%s has no earlier images to roll back to", r.Stack)
		}
		restore = current.Previous
		if previous != nil {
			r.Ref, r.Commits = previous.Ref, previous.Commits
		}
	}
	job, err := s.p.Core.StartJob(ctx, title)
	if err != nil {
		return nil, err
	}
	r.Job, r.Status, r.StartedAt = job.ID, running, job.StartedAt
	s.running[key] = *r
	return restore, nil
}

func (s *Service) run(ctx context.Context, r Rollout, title string) (Rollout, error) {
	key, err := stackstate.Current(s.p.AppDir(), r.Stack)
	if err != nil {
		return Rollout{}, err
	}
	restore, err := s.begin(ctx, &r, key, title)
	if err != nil {
		return Rollout{}, err
	}
	done := make(chan Rollout, 1)
	go func() { done <- s.finish(context.WithoutCancel(ctx), key, r, restore) }()
	select {
	case r := <-done:
		if r.Status == cancelled {
			return r, fmt.Errorf("%s cancelled", r.Kind)
		}
		if r.Status == failed {
			return r, errors.New(r.Error)
		}
		return r, nil
	case <-ctx.Done():
		return Rollout{}, ctx.Err()
	}
}

// finish records the outcome before notifying clients that the job ended.
func (s *Service) finish(ctx context.Context, key string, r Rollout, restore map[string]string) Rollout {
	err := s.deploy(ctx, &r, restore)
	r.Status, r.EndedAt = succeeded, time.Now()
	var images map[string]string
	if err != nil {
		r.Status, r.Error = failed, err.Error()
		if s.wasCancelled(ctx, r.Job) {
			r.Status = cancelled
		}
	} else if images, err = s.p.Core.Images(ctx, r.Stack); err != nil {
		slog.Warn("The deployed image IDs could not be recorded", "stack", r.Stack, "err", err)
	}
	s.mu.Lock()
	if err := s.history.add(key, record{Rollout: r, Images: images}); err != nil {
		slog.Error("The rollout could not be added to the history", "stack", r.Stack, "err", err)
	}
	delete(s.running, key)
	s.mu.Unlock()
	if r.Status == cancelled {
		return r // The host has already ended the job.
	}
	if _, err := s.p.Core.FinishJob(ctx, r.Job, r.Error); err != nil {
		slog.Warn("The job could not be finished", "job", r.Job, "err", err)
	}
	return r
}

type stepRequest struct {
	Stage   string  `json:"stage"`
	Rollout Rollout `json:"rollout"`
}

// step runs every deploy.step contributor at the stage, in the order the core
// lists them, and stops at the first that fails.
func (s *Service) step(ctx context.Context, stage string, r Rollout) error {
	ids, err := s.p.Core.Contributors(ctx, stepPoint)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.p.Core.CallContributor(ctx, id, stepPoint+".Run", nil, stepRequest{stage, r}); err != nil {
			return fmt.Errorf("the %s plugin's step: %w", id, err)
		}
	}
	return nil
}
