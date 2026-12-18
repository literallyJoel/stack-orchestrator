// Package attention decides what on the dashboard needs a person's attention,
// from what the monitor has measured. It reads no docker or disk itself, so the
// rules are plain functions of their input.
package attention

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plural"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
)

// Severities, most urgent first.
const (
	Critical = "critical"
	Warning  = "warning"
	Info     = "info"
)

// Thresholds of the rules.
const (
	// DiskWarnPercent and DiskCriticalPercent are the host disk's use.
	DiskWarnPercent     = 90.0
	DiskCriticalPercent = 95.0
	// DockerReclaimableWarnBytes is how much Docker can free before it is worth saying.
	DockerReclaimableWarnBytes = 20_000_000_000
	// CertWarnDays and CertCriticalDays are how long before a certificate expires.
	CertWarnDays     = 14
	CertCriticalDays = 3
	// RestartLoopRestarts within RestartLoopWindow of the last start is a loop.
	RestartLoopRestarts = 3
	RestartLoopWindow   = 10 * time.Minute
	// StartingTooLong is how long a health check may say "starting".
	StartingTooLong = 5 * time.Minute
	// EndpointDownChecks is how many probes in a row must fail to call it down.
	EndpointDownChecks = 2
	// FailedJobWindow is how long a failed job is news.
	FailedJobWindow = 24 * time.Hour
)

// Targets say what to open for an item: Kind is one of the constants below and
// ID names the thing, when it is one.
const (
	TargetService  = "service"
	TargetStack    = "stack"
	TargetJob      = "job"
	TargetEndpoint = "endpoint"
	TargetHost     = "host"
	TargetDocker   = "docker"
)

type Target struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// Item is one problem.
type Item struct {
	// ID is stable while the problem lasts, such as "unhealthy:web-1".
	ID string `json:"id"`
	// Severity is critical, warning or info.
	Severity string `json:"severity"`
	// Kind is the rule: unhealthy, restart-loop, oom, exited, not-running,
	// starting, disk, docker-space, job-failed, deploy-failed, endpoint-down,
	// cert-expiring, docker-unreachable.
	Kind string `json:"kind"`
	// Message is one short sentence for a person.
	Message string `json:"message"`
	Target  Target `json:"target"`
}

// Input is what the rules read.
type Input struct {
	Now time.Time
	// DockerError is why docker could not be reached, or "".
	DockerError string
	// StackRunning is whether the active stack has a container running.
	StackRunning bool
	States       []stats.ContainerState
	// Expected are the services the active stack defines, or nil when not known.
	Expected []string
	Host     stats.Host
	HostOK   bool
	// Disk is Docker's disk use, or nil before it is measured.
	Disk      *stats.DiskUsage
	Jobs      []jobs.Info
	Endpoints []endpoints.Status
}

// Evaluate returns the problems, most severe first.
func Evaluate(in Input) []Item {
	items := []Item{}
	add := func(id, severity, kind, message string, target Target) {
		items = append(items, Item{ID: id, Severity: severity, Kind: kind, Message: message, Target: target})
	}
	if in.DockerError != "" {
		add("docker-unreachable", Critical, "docker-unreachable", "Docker can't be reached, so containers are not being watched.", Target{Kind: TargetDocker})
	}

	present := map[string]bool{}
	for _, c := range in.States {
		present[c.Service] = true
		name := cmp.Or(c.Service, c.Container)
		target := Target{Kind: TargetService, ID: c.Service}
		started := time.Time{}
		if c.StartedAt != nil {
			started = *c.StartedAt
		}
		switch {
		case c.State == "restarting":
			add("restart-loop:"+c.Container, Critical, "restart-loop", fmt.Sprintf("%s keeps restarting (%d restarts).", name, c.Restarts), target)
		case c.Restarts >= RestartLoopRestarts && c.State == "running" && in.Now.Sub(started) < RestartLoopWindow:
			add("restart-loop:"+c.Container, Critical, "restart-loop", fmt.Sprintf("%s restarted %d times and has only been up %s.", name, c.Restarts, duration(in.Now.Sub(started))), target)
		}
		switch {
		case c.OOMKilled && c.State != "running":
			add("oom:"+c.Container, Critical, "oom", name+" was killed for running out of memory.", target)
		case c.OOMKilled:
			add("oom:"+c.Container, Warning, "oom", name+" was killed for running out of memory, and has started again.", target)
		}
		switch {
		case c.Health == stats.HealthUnhealthy:
			add("unhealthy:"+c.Container, Critical, "unhealthy", name+" is unhealthy.", target)
		case c.Health == stats.HealthStarting && c.State == "running" && !started.IsZero() && in.Now.Sub(started) > StartingTooLong:
			add("starting:"+c.Container, Warning, "starting", fmt.Sprintf("%s has been starting for %s.", name, duration(in.Now.Sub(started))), target)
		}
		switch c.State {
		case "exited":
			// A service that ran and finished, such as a migration, is not a problem.
			if c.ExitCode != 0 && !c.OOMKilled {
				add("exited:"+c.Container, Critical, "exited", fmt.Sprintf("%s exited with code %d.", name, c.ExitCode), target)
			}
		case "dead":
			add("exited:"+c.Container, Critical, "exited", name+" is dead.", target)
		case "paused":
			add("exited:"+c.Container, Warning, "exited", name+" is paused.", target)
		}
	}
	// With nothing started, the stack is stopped, which may be meant.
	if len(in.States) > 0 {
		for _, svc := range in.Expected {
			if !present[svc] {
				add("not-running:"+svc, Warning, "not-running", svc+" has no container, though the stack defines it.", Target{Kind: TargetService, ID: svc})
			}
		}
	}

	if in.HostOK && in.Host.DiskTotalBytes > 0 {
		pct := float64(in.Host.DiskUsedBytes) / float64(in.Host.DiskTotalBytes) * 100
		switch {
		case pct >= DiskCriticalPercent:
			add("disk", Critical, "disk", fmt.Sprintf("The disk is %.0f%% full.", pct), Target{Kind: TargetHost})
		case pct >= DiskWarnPercent:
			add("disk", Warning, "disk", fmt.Sprintf("The disk is %.0f%% full.", pct), Target{Kind: TargetHost})
		}
	}
	if in.Disk != nil && in.Disk.ReclaimableBytes >= DockerReclaimableWarnBytes {
		add("docker-space", Warning, "docker-space", fmt.Sprintf("Docker can free %s by removing what is unused.", bytes(in.Disk.ReclaimableBytes)), Target{Kind: TargetDocker})
	}

	if job, ok := lastFinished(in.Jobs); ok && job.Status == jobs.Failed && in.Now.Sub(job.EndedAt) < FailedJobWindow {
		kind, severity := "job-failed", Warning
		if strings.HasPrefix(job.Title, "roll out ") || strings.HasPrefix(job.Title, "roll back ") {
			kind, severity = "deploy-failed", Critical
		}
		add(kind+":"+job.ID, severity, kind, fmt.Sprintf("The last job, %s, failed.", job.Title), Target{Kind: TargetJob, ID: job.ID})
	}

	if in.StackRunning {
		for _, e := range in.Endpoints {
			if e.Checked && !e.Up && e.ConsecutiveFailures >= EndpointDownChecks {
				add("endpoint-down:"+e.ID, Critical, "endpoint-down", fmt.Sprintf("%s is down (%s).", e.Name, why(e)), Target{Kind: TargetEndpoint, ID: e.ID})
			}
		}
	}
	for _, e := range in.Endpoints {
		if e.CertExpiresAt == nil {
			continue
		}
		days := int(e.CertExpiresAt.Sub(in.Now).Hours() / 24)
		switch {
		case e.CertExpiresAt.Before(in.Now):
			add("cert:"+e.ID, Critical, "cert-expiring", fmt.Sprintf("The certificate of %s has expired.", e.Name), Target{Kind: TargetEndpoint, ID: e.ID})
		case days < CertCriticalDays:
			add("cert:"+e.ID, Critical, "cert-expiring", fmt.Sprintf("The certificate of %s expires in %s.", e.Name, plural.Count(max(days, 0), "day", "days")), Target{Kind: TargetEndpoint, ID: e.ID})
		case days < CertWarnDays:
			add("cert:"+e.ID, Warning, "cert-expiring", fmt.Sprintf("The certificate of %s expires in %d days.", e.Name, days), Target{Kind: TargetEndpoint, ID: e.ID})
		}
	}

	rank := map[string]int{Critical: 0, Warning: 1, Info: 2}
	slices.SortStableFunc(items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(rank[a.Severity], rank[b.Severity]), cmp.Compare(a.ID, b.ID))
	})
	return items
}

// lastFinished is the job that ended most recently, leaving out those that only
// follow a log.
func lastFinished(list []jobs.Info) (jobs.Info, bool) {
	var last jobs.Info
	found := false
	for _, j := range list {
		if j.Status == jobs.Running || strings.HasPrefix(j.Title, "logs ") {
			continue
		}
		if !found || j.EndedAt.After(last.EndedAt) {
			last, found = j, true
		}
	}
	return last, found
}

func why(e endpoints.Status) string {
	if e.Error != "" {
		return e.Error
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

func duration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return plural.Count(int(d.Minutes()), "minute", "minutes")
	}
	return plural.Count(int(d.Hours()), "hour", "hours")
}

func bytes(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}
