// Package checks runs stack diagnostics and keeps their structured results.
package checks

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

type Status string

const (
	Pending Status = "pending"
	Passed  Status = "passed"
	Warning Status = "warning"
	Failed  Status = "failed"
	Error   Status = "error"
)

// Finding describes one diagnostic without embedding its command or log.
type Finding struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Status Status      `json:"status"`
	Hint   string      `json:"hint,omitempty"`
	CanFix bool        `json:"canFix"`
	Fixes  []FixOption `json:"fixes,omitempty"`
}

type FixOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Report struct {
	Repairing string     `json:"repairing,omitempty"`
	Job       *jobs.Info `json:"job,omitempty"`
	Findings  []Finding  `json:"findings"`
}

type Target struct {
	Workspace string
	Stack     string
	Dir       string
	Checks    []config.Check
}

type scope struct{ workspace, stack string }

func (t Target) scope() scope { return scope{t.Workspace, t.Stack} }

type run struct {
	repair   string
	job      string
	target   Target
	findings []Finding
}

type Manager struct {
	jobs   *jobs.Manager
	mu     sync.Mutex
	latest map[scope]*run
	byJob  map[string]*run
}

func New(manager *jobs.Manager) *Manager {
	return &Manager{jobs: manager, latest: map[scope]*run{}, byJob: map[string]*run{}}
}

func (m *Manager) Report(target Target) Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.latest[target.scope()]
	if !matches(current, target) {
		return Report{Findings: pending(target.Checks)}
	}
	return m.report(current)
}

func (m *Manager) ReportForJob(id string) (Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.byJob[id]
	if !ok {
		return Report{}, fmt.Errorf("no diagnostic report for job %q", id)
	}
	return m.report(current), nil
}

func (m *Manager) report(current *run) Report {
	info, _ := m.jobs.Info(current.job)
	report := Report{Job: &info, Findings: slices.Clone(current.findings)}
	if info.Status == jobs.Running {
		report.Repairing = current.repair
	}
	return report
}

func (m *Manager) Run(target Target) (jobs.Info, error) {
	if len(target.Checks) == 0 {
		return jobs.Info{}, errors.New("configure checks for this stack first")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running(m.latest[target.scope()]) {
		return jobs.Info{}, errors.New("this stack already has a diagnostic job running")
	}
	current := &run{target: target, findings: pending(target.Checks)}
	return m.startLocked(current, "check "+target.Stack, func(ctx context.Context, log func(string)) error {
		for i, def := range target.Checks {
			if err := m.probe(ctx, current, i, def, log); err != nil {
				return err
			}
		}
		return nil
	}), nil
}

// Fix runs the configured repair for a current finding, then checks it again.
func (m *Manager) Fix(target Target, id, reportID, fixID string) (jobs.Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.latest[target.scope()]
	if !matches(current, target) || current.job != reportID || m.running(current) {
		return jobs.Info{}, errors.New("run the checks and wait for the report before applying a fix")
	}
	index := slices.IndexFunc(current.findings, func(f Finding) bool { return f.ID == id && f.CanFix })
	if index < 0 {
		return jobs.Info{}, fmt.Errorf("check %q has no available fix", id)
	}
	def := target.Checks[index]
	options := def.Fixes
	if fixID == "" && len(options) == 1 {
		fixID = options[0].ID
	}
	if fixID == "" {
		return jobs.Info{}, fmt.Errorf("check %q has multiple fixes; choose a fix ID from its report", id)
	}
	i := slices.IndexFunc(options, func(f config.CheckFix) bool { return f.ID == fixID })
	if i < 0 {
		return jobs.Info{}, fmt.Errorf("check %q has no fix %q", id, fixID)
	}
	fix := options[i]
	current = &run{target: target, repair: def.Name, findings: slices.Clone(current.findings)}
	return m.startLocked(current, "fix "+def.Name, func(ctx context.Context, log func(string)) error {
		log("== " + fix.Label)
		if err := target.command(fix.Run)(ctx, log); err != nil {
			return err
		}
		return m.probe(ctx, current, index, def, log)
	}), nil
}

// The caller holds m.mu from the eligibility check until both indexes point
// to the new run. A fix keeps the original report available by job ID.
func (m *Manager) startLocked(current *run, title string, fn jobs.Func) jobs.Info {
	info := m.jobs.Start(title, fn)
	current.job = info.ID
	m.latest[current.target.scope()] = current
	m.byJob[info.ID] = current
	return info
}

func (m *Manager) running(current *run) bool {
	if current == nil {
		return false
	}
	info, _ := m.jobs.Info(current.job)
	return info.Status == jobs.Running
}

func matches(current *run, target Target) bool {
	return current != nil && current.target.Dir == target.Dir && config.EqualChecks(current.target.Checks, target.Checks)
}

func pending(defs []config.Check) []Finding {
	out := make([]Finding, 0, len(defs))
	for _, def := range defs {
		out = append(out, Finding{ID: def.ID, Name: def.Name, Status: Pending})
	}
	return out
}

func (t Target) command(command string) jobs.Func {
	env := []string{"ORCHESTRATOR_WORKSPACE=" + t.Workspace, "ORCHESTRATOR_STACK=" + t.Stack}
	return jobs.Command(t.Dir, env, "sh", "-c", command)
}

func (m *Manager) probe(ctx context.Context, current *run, index int, def config.Check, log func(string)) error {
	log("== " + def.Name)
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := current.target.command(def.Run)(probeCtx, log)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	finding := Finding{ID: def.ID, Name: def.Name, Status: Passed}
	if err != nil {
		finding.Status, finding.Hint = Error, err.Error()
		var exit *exec.ExitError
		// Shell statuses 126 and 127 indicate execution failures. Higher
		// statuses can mean a signal, so only offer repairs for check failures.
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 126 {
			finding.Status, finding.Hint = Failed, def.Hint
			if def.Warning {
				finding.Status = Warning
			}
			for _, fix := range def.Fixes {
				finding.Fixes = append(finding.Fixes, FixOption{ID: fix.ID, Label: fix.Label})
			}
			finding.CanFix = len(finding.Fixes) > 0
		}
	}
	m.mu.Lock()
	current.findings[index] = finding
	m.mu.Unlock()
	log(string(finding.Status))
	return nil
}
