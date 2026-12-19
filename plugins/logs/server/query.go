package main

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

// The UI and contributors never send a backend query or select a Compose project.
type Query struct {
	Stack     string    `json:"stack"`
	Services  []string  `json:"services"`
	Container string    `json:"container"`
	Level     string    `json:"level"`
	Text      string    `json:"text"`
	Field     string    `json:"field"`
	Value     string    `json:"value"`
	Seconds   int       `json:"seconds"`
	End       time.Time `json:"end"`
}

type window struct {
	Query
	project string
	exclude []string
	start   time.Time
	step    time.Duration
}

type Entry = logging.Entry

type Bucket struct {
	Time   time.Time `json:"time"`
	Count  int64     `json:"count"`
	Errors int64     `json:"errors"`
}

type Result struct {
	Entries   []Entry   `json:"entries"`
	Buckets   []Bucket  `json:"buckets"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Step      int       `json:"step"`
	Warnings  []string  `json:"warnings,omitempty"`
	Truncated bool      `json:"truncated"`
}

// Backends own query compilation, transport and decoding. Contributors supply
// context separately, so an outage cannot remove the underlying log records.
type logStore interface {
	search(context.Context, window) ([]Entry, bool, error)
	volume(context.Context, window) ([]Bucket, error)
}

type coreAPI interface {
	LogScope(context.Context, string) (logging.Scope, error)
	LogEntries(context.Context, logging.Request) (logging.Batch, error)
}

type service struct {
	core     coreAPI
	projects []string
	exclude  []string
	mu       sync.RWMutex
	store    logStore
	startErr error
}

var fieldName = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$")

const (
	maxSeconds   = int(logging.MaxWindow / time.Second)
	chartBuckets = 60
)

func (q Query) validate(exclude []string) error {
	switch {
	case q.Seconds < 1 || q.Seconds > maxSeconds:
		return errors.New("Select a range of up to seven days.")
	case (q.Field == "") != (q.Value == "") || q.Field != "" && !fieldName.MatchString(q.Field):
		return errors.New("Enter a valid JSON field and its exact value together.")
	case len(q.Text) > 512 || len(q.Container) > 128 || len(q.Value) > 512 || len(q.Services) > 32 ||
		(q.Level != "" && !logging.ValidLevel(q.Level)):
		return errors.New("Check the search filters.")
	}
	for _, name := range q.Services {
		if !logging.ValidService(name) || slices.Contains(exclude, name) {
			return errors.New("That service is invalid or excluded from logging.")
		}
	}
	return nil
}

func (s *service) resolve(ctx context.Context, q Query) (logStore, window, error) {
	var w window
	if err := q.validate(s.exclude); err != nil {
		return nil, w, err
	}
	s.mu.RLock()
	store, startErr := s.store, s.startErr
	s.mu.RUnlock()
	if startErr != nil {
		return nil, w, startErr
	}
	if store == nil {
		return nil, w, errors.New("Logs is waiting for a connection. Check the server’s Logs plugin settings.")
	}
	stack, err := s.core.LogScope(ctx, q.Stack)
	if err != nil || stack.Stack == "" || stack.Project == "" {
		return nil, w, errors.New("Select a stack in this workspace.")
	}
	if len(s.projects) > 0 && !slices.Contains(s.projects, stack.Project) {
		return nil, w, errors.New("This Compose project is not selected for collection in Logs settings.")
	}
	q.Stack = stack.Stack
	if q.End.IsZero() {
		q.End = time.Now().UTC()
	}
	step := (q.Seconds + chartBuckets - 1) / chartBuckets
	w = window{
		Query: q, project: stack.Project, exclude: s.exclude,
		start: q.End.Add(-time.Duration(q.Seconds) * time.Second),
		step:  time.Duration(step) * time.Second,
	}
	return store, w, nil
}

func (w window) request() logging.Request {
	return logging.Request{Stack: w.Stack, Start: w.start, End: w.End, Limit: logging.MaxEntries}
}

func (s *service) Volume(ctx context.Context, stack string) ([]Bucket, error) {
	store, w, err := s.resolve(ctx, Query{Stack: stack, Seconds: 900})
	if err != nil {
		return nil, err
	}
	return store.volume(ctx, w)
}

func (s *service) Search(ctx context.Context, q Query) (Result, error) {
	store, w, err := s.resolve(ctx, q)
	if err != nil {
		return Result{}, err
	}
	result := Result{Start: w.start, End: w.End, Step: int(w.step / time.Second)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var extra []Entry
	var volumeErr error
	wg.Go(func() { result.Buckets, volumeErr = store.volume(ctx, w) })
	wg.Go(func() { extra, result.Warnings = s.sources(ctx, w) })
	result.Entries, result.Truncated, err = store.search(ctx, w)
	if err != nil {
		cancel()
	}
	wg.Wait()
	if err != nil {
		return Result{}, err
	}
	if volumeErr != nil {
		result.Warnings = append(result.Warnings, "Log volume is unavailable.")
	}
	result.Entries = append(result.Entries, extra...)
	slices.SortStableFunc(result.Entries, func(a, b Entry) int { return a.Time.Compare(b.Time) })
	return result, nil
}

// Recent lets a user jump to an incident outside the current search. It never
// scans a week of container logs to populate the event picker.
func (s *service) Recent(ctx context.Context, stack string) ([]Entry, error) {
	_, w, err := s.resolve(ctx, Query{Stack: stack, Seconds: maxSeconds})
	if err != nil {
		return nil, err
	}
	req := w.request()
	req.MarkersOnly = true
	batch, err := s.core.LogEntries(ctx, req)
	if err != nil {
		return nil, errors.New("Recent log events are unavailable.")
	}
	events := slices.DeleteFunc(batch.Entries, func(e Entry) bool { return slices.Contains(w.exclude, e.Service) })
	return events[:min(50, len(events))], nil
}

func (s *service) sources(ctx context.Context, w window) ([]Entry, []string) {
	batch, err := s.core.LogEntries(ctx, w.request())
	if err != nil {
		return nil, []string{"Additional log sources are unavailable."}
	}
	var warnings []string
	for _, id := range batch.Unavailable {
		warnings = append(warnings, "No context from "+id+".")
	}
	if batch.Truncated {
		warnings = append(warnings, "Some additional source records were omitted. Narrow the time range.")
	}
	return slices.DeleteFunc(batch.Entries, func(e Entry) bool { return !w.matches(e) }), warnings
}

// Preserve stack-wide context across filters. A service or container marker
// only belongs to that service or container, regardless of its message.
func (w window) matches(e Entry) bool {
	if slices.Contains(w.exclude, e.Service) {
		return false
	}
	if len(w.Services) > 0 && (e.Marker == "" || e.Service != "") && !slices.Contains(w.Services, e.Service) {
		return false
	}
	if w.Container != "" && (e.Marker == "" || e.Container != "") && w.Container != e.Container {
		return false
	}
	if e.Marker != "" {
		return true
	}
	return (w.Level == "" || e.Level == w.Level) &&
		(w.Field == "" || e.Fields[w.Field] == w.Value) &&
		(w.Text == "" || strings.Contains(strings.ToLower(e.Message), strings.ToLower(w.Text)))
}
