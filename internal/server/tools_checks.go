package server

import (
	"context"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/checks"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

func (t *coreTools) checksTarget(args map[string]any) (checks.Target, error) {
	root, _, stack, err := t.selectedStack(args)
	if err != nil {
		return checks.Target{}, err
	}
	return checkTarget(root, stack)
}

func (t *coreTools) checksRun(ctx context.Context, args map[string]any) (any, error) {
	target, err := t.checksTarget(args)
	if err != nil {
		return nil, err
	}
	info, err := t.track(t.d.Checks.Run(target))
	if err != nil {
		return nil, err
	}
	return t.startedDiagnostic(ctx, target, args, info)
}

func (t *coreTools) checksReport(ctx context.Context, args map[string]any) (any, error) {
	target, err := t.checksTarget(args)
	if err != nil {
		return nil, err
	}
	return t.diagnosticReport(ctx, target.Stack, t.d.Checks.Report(target), args, 0)
}

func (t *coreTools) checksFix(ctx context.Context, args map[string]any) (any, error) {
	target, err := t.checksTarget(args)
	if err != nil {
		return nil, err
	}
	id, err := requireArg(args, "check")
	if err != nil {
		return nil, err
	}
	report, err := requireArg(args, "job")
	if err != nil {
		return nil, err
	}
	info, err := t.track(t.d.Checks.Fix(target, id, report, argString(args, "fix")))
	if err != nil {
		return nil, err
	}
	return t.startedDiagnostic(ctx, target, args, info)
}

func (t *coreTools) startedDiagnostic(ctx context.Context, target checks.Target, args map[string]any, info jobs.Info) (any, error) {
	report, err := t.d.Checks.ReportForJob(info.ID)
	if err != nil {
		return nil, err
	}
	return t.diagnosticReport(ctx, target.Stack, report, args, 10*time.Second)
}

func (t *coreTools) diagnosticReport(ctx context.Context, stack string, report checks.Report, args map[string]any, wait time.Duration) (any, error) {
	wait = jobWaitDuration(args["waitSeconds"], wait)
	if wait > 0 && report.Job != nil && report.Job.Status == jobs.Running {
		if _, err := t.waitJob(ctx, report.Job.ID, wait); err != nil {
			return nil, err
		}
		var err error
		report, err = t.d.Checks.ReportForJob(report.Job.ID)
		if err != nil {
			return nil, err
		}
	}
	counts := map[checks.Status]int{}
	findings := []checks.Finding{}
	all := argBool(args, "all")
	for _, finding := range report.Findings {
		counts[finding.Status]++
		if all || (finding.Status != checks.Passed && finding.Status != checks.Pending) {
			findings = append(findings, finding)
		}
	}
	out := map[string]any{"stack": stack, "counts": counts, "findings": findings}
	if report.Job != nil {
		out["job"] = report.Job.ID
		out["jobStatus"] = report.Job.Status
		if report.Job.Error != "" {
			out["error"] = report.Job.Error
		}
	}
	return out, nil
}
