package coreapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

type Job = protocol.Job

func jobFrom(info jobs.Info) Job {
	return Job{ID: info.ID, Title: info.Title, Status: string(info.Status), StartedAt: info.StartedAt, EndedAt: info.EndedAt, Error: info.Error}
}

// pluginJob is a running job a plugin started, which only that plugin may
// finish.
type pluginJob struct {
	owner  identity.Caller
	finish chan<- error
}

// startJob starts a job that runs until the plugin that called finishes it,
// the user cancels it, or the plugin's stream ends.
func (a *API) startJob(ctx context.Context, title string) Job {
	caller, peer := identity.CallerFrom(ctx), rpc.PeerFrom(ctx)
	finish := make(chan error, 1)
	run := func(ctx context.Context, _ func(string)) error {
		select {
		case err := <-finish:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-peer.Done():
			return fmt.Errorf("the %s plugin stopped", caller.PluginID())
		}
	}
	ended := func(final jobs.Info) {
		a.mu.Lock()
		delete(a.running, final.ID)
		a.mu.Unlock()
		if final.Status == jobs.Cancelled {
			_ = peer.Send(protocol.CancelJobEvent, protocol.JobRef{ID: final.ID})
		}
	}
	// Held until the job is listed, so it cannot end first.
	a.mu.Lock()
	defer a.mu.Unlock()
	info := a.jobs.StartWithCompletion(title, run, ended)
	a.running[info.ID] = pluginJob{owner: caller, finish: finish}
	return jobFrom(info)
}

// finishJob ends the calling plugin's own job: it succeeds when failure is
// empty, and fails with failure otherwise.
func (a *API) finishJob(ctx context.Context, id, failure string) (Job, error) {
	caller := identity.CallerFrom(ctx)
	a.mu.Lock()
	j, ok := a.running[id]
	mine := ok && j.owner == caller
	if mine {
		delete(a.running, id)
	}
	a.mu.Unlock()
	if !mine {
		if info, err := a.jobs.Info(id); err == nil && info.Status == jobs.Running {
			return Job{}, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("the job %s was started by another caller", id)}
		}
		return Job{}, fmt.Errorf("the job %s is not running", id)
	}
	var err error
	if failure != "" {
		err = errors.New(failure)
	}
	j.finish <- err
	info, err := a.jobs.Wait(ctx, id)
	return jobFrom(info), err
}

// runInJob runs fn inside a running job, which a plugin usually started or was
// passed: fn's output goes into the job, its context carries the job's ID,
// and it ends when the job does, so a cancelled job stops what it asked for.
func (a *API) runInJob(ctx context.Context, job string, fn jobs.Func) error {
	if info, err := a.jobs.Info(job); err != nil || info.Status != jobs.Running {
		return fmt.Errorf("the job %s is not running", job)
	}
	ctx, cancel := context.WithCancel(jobs.WithID(ctx, job))
	defer cancel()
	go func() {
		_, _ = a.jobs.Wait(ctx, job)
		cancel()
	}()
	return fn(ctx, func(line string) { _ = a.jobs.Log(job, line) })
}
