package main

import (
	"context"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

func (s *Service) logEntries(_ context.Context, q logging.Request) ([]logging.Entry, error) {
	state, past, err := s.snapshot(q.Stack)
	if err != nil {
		return nil, err
	}

	// Each stack runs one deployment at a time, newest attempt first.
	var entries []logging.Entry
	add := func(r Rollout, at time.Time, status string) {
		if len(entries) < q.Limit && q.Contains(at) {
			entries = append(entries, r.marker(at, status))
		}
	}
	if r := state.Running; r != nil {
		add(*r, r.StartedAt, "started")
	}
	for _, r := range past {
		add(r.Rollout, r.EndedAt, r.Status)
		add(r.Rollout, r.StartedAt, "started")
	}
	return entries, nil
}

func (r Rollout) marker(at time.Time, status string) logging.Entry {
	// Never expose errors or job output. A failed checkout must not replace
	// the last applied revision in a reader's history.
	fields := map[string]string{"job": r.Job, "status": status, "ref": r.Ref}
	level, prefix := "info", "attempt."
	switch status {
	case succeeded:
		prefix = "commit."
	case failed:
		level = "error"
	case cancelled:
		level = "warn"
	}
	if status != "started" {
		for repo, commit := range r.Commits {
			fields[prefix+repo] = commit
		}
	}
	label := "Deployment"
	if r.Kind == "rollback" {
		label = "Rollback"
	}
	return logging.Entry{
		Time: at, Level: level, Fields: fields, Marker: label,
		Message: strings.TrimSpace(r.Kind+" "+r.Ref) + " " + status,
	}
}
