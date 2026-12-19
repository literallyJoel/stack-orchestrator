package pluginsdk

import (
	"context"
	"log/slog"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
)

// Job represents an entry in the jobs panel. A running job's EndedAt is zero.
type Job protocol.Job

// StartJob starts a job in the jobs panel, which runs until FinishJob.
func (c *Core) StartJob(ctx context.Context, title string) (Job, error) {
	var job Job
	err := c.Call(ctx, "jobs.start", &job, title)
	return job, err
}

// LogJob adds a line to a running job's output.
func (c *Core) LogJob(ctx context.Context, id, line string) error {
	return c.Call(ctx, "jobs.log", nil, id, line)
}

// FinishJob ends a job the plugin started, as failed with errMsg unless that
// is empty.
func (c *Core) FinishJob(ctx context.Context, id, errMsg string) (Job, error) {
	var job Job
	err := c.Call(ctx, "jobs.finish", &job, id, errMsg)
	return job, err
}

// LogTo returns a function that adds lines to a running job's output, such as
// a job another plugin passed to one of this plugin's methods. A line that
// cannot be added is logged, not returned.
func (c *Core) LogTo(job string) func(line string) {
	return func(line string) {
		if err := c.LogJob(context.Background(), job, line); err != nil {
			slog.Warn("A job line could not be logged", "err", err)
		}
	}
}

type jobKey struct{}

// JobID returns the ID of the job whose function RunJob gave ctx, so the
// function can hand it to a call that writes into the job.
func JobID(ctx context.Context) string {
	id, _ := ctx.Value(jobKey{}).(string)
	return id
}

// JobFunc receives the lifetime and output of one background job.
type JobFunc = func(ctx context.Context, log func(line string)) error

// RunJob starts a job in the jobs panel titled title, and runs fn in the
// background with a log that adds lines to the job's output. The job ends when
// fn returns, failed with its error unless that is nil. fn's context ends when
// the user cancels the job or the plugin stops. Run waits for fn to return.
func (p *Plugin) RunJob(ctx context.Context, title string, fn JobFunc) (Job, error) {
	job, err := p.Core.StartJob(ctx, title)
	if err != nil {
		return Job{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// A jobs.start reply can race with shutdown. Check under the same
	// lock stopJobs takes before waiting for the last worker.
	if p.Core.peer.Load() == nil {
		return Job{}, errNotConnected
	}
	jobCtx, cancel := context.WithCancel(context.WithValue(context.Background(), jobKey{}, job.ID))
	p.jobs[job.ID] = cancel
	p.jobWG.Go(func() {
		defer func() {
			cancel()
			p.mu.Lock()
			delete(p.jobs, job.ID)
			p.mu.Unlock()
		}()
		var msg string
		if err := fn(jobCtx, p.Core.LogTo(job.ID)); err != nil {
			msg = err.Error()
		}
		// A cancelled job has already ended in the core, so finishing it fails.
		if _, err := p.Core.FinishJob(context.Background(), job.ID, msg); err != nil && jobCtx.Err() == nil {
			slog.Warn("A job could not be finished", "err", err)
		}
	})
	return job, nil
}

func (p *Plugin) stopJobs() {
	p.mu.Lock()
	for _, cancel := range p.jobs {
		cancel()
	}
	p.mu.Unlock()
	p.jobWG.Wait()
}
