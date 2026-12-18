package server

import (
	"context"
	"errors"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// maxJobWait bounds one job_wait call. Agents stop waiting on a tool call after
// a while (Codex after 60 seconds by default), so a long job is waited on in
// several calls rather than one that the agent gives up on.
const maxJobWait = 50 * time.Second

const jobWaitTail = 40

func (t *coreTools) jobWait(ctx context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	wait := jobWaitDuration(args["timeout"], maxJobWait)
	if wait == 0 {
		wait = maxJobWait
	}
	info, err := t.waitJob(ctx, id, wait)
	if err != nil {
		return nil, err
	}
	if info.Status == jobs.Running {
		return map[string]any{"job": info, "next": "Still running. Call job_wait again to keep waiting."}, nil
	}
	lines, err := t.d.Jobs.Output(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": info, "logTail": lines[max(0, len(lines)-jobWaitTail):]}, nil
}

func (t *coreTools) jobCancel(_ context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	if _, ok := t.started.Load(id); !ok {
		return nil, errors.New("an agent can only cancel jobs it started")
	}
	return nil, t.d.Jobs.Cancel(id)
}

func (t *coreTools) track(info jobs.Info, err error) (jobs.Info, error) {
	if err == nil {
		t.started.Store(info.ID, struct{}{})
	}
	return info, err
}

func jobWaitDuration(raw any, fallback time.Duration) time.Duration {
	seconds, ok := raw.(float64)
	if !ok || seconds < 0 {
		return fallback
	}
	return time.Duration(min(seconds, maxJobWait.Seconds()) * float64(time.Second))
}

func (t *coreTools) waitJob(ctx context.Context, id string, wait time.Duration) (jobs.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return t.d.Jobs.Wait(ctx, id)
}
