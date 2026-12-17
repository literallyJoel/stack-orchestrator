package activity

import (
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// Titles the deploy plugin gives its jobs ("roll out <stack> to <ref>" and
// "roll back <stack>"), which make a job a deploy or a rollback. A plugin that
// deploys differently can add items of its own with Log.Add.
const (
	deployPrefix   = "roll out "
	rollbackPrefix = "roll back "
	// logsPrefix is the title of a job that follows a service's log. Such a job
	// runs until someone cancels it, which is no news.
	logsPrefix = "logs "
)

// FromJob returns the item for a job's change of state: its start, or its end.
// A job that is only following a log gives none. The item holds the job's title,
// which a plugin or the core chose, and its status; never its output or error.
func FromJob(info jobs.Info) (Item, bool) {
	if strings.HasPrefix(info.Title, logsPrefix) {
		return Item{}, false
	}
	kinds := [2]string{JobStarted, JobFinished}
	switch {
	case strings.HasPrefix(info.Title, deployPrefix):
		kinds = [2]string{DeployStarted, DeployFinished}
	case strings.HasPrefix(info.Title, rollbackPrefix):
		kinds = [2]string{RollbackStarted, RollbackFinished}
	}
	it := Item{Job: info.ID}
	if info.Status == jobs.Running {
		it.Time, it.Kind, it.Severity, it.Message = info.StartedAt, kinds[0], Info, "Started: "+info.Title
		return it, true
	}
	it.Time, it.Kind, it.Status = info.EndedAt, kinds[1], string(info.Status)
	switch info.Status {
	case jobs.Succeeded:
		it.Severity, it.Message = Success, info.Title+" succeeded"
	case jobs.Failed:
		it.Severity, it.Message = Error, info.Title+" failed"
	case jobs.Cancelled:
		it.Severity, it.Message = Warning, info.Title+" was cancelled"
	default:
		return Item{}, false
	}
	return it, true
}
