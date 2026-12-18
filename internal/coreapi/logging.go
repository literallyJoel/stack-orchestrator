package coreapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

type logSources interface {
	Contributors(string) ([]string, error)
	CallContributor(context.Context, string, string, []json.RawMessage) (json.RawMessage, error)
}

// RegisterLogging exposes only stack identity and the records plugins choose
// to share. No viewer can call a source's other methods through this API.
func (a *API) RegisterLogging(srv *rpc.Server, sources logSources, resolve func(string) (logging.Scope, error)) {
	scope := func(ctx context.Context, stack string) (logging.Scope, error) {
		if err := a.RequireCapability(ctx, "logReader"); err != nil {
			return logging.Scope{}, err
		}
		return resolve(stack)
	}
	srv.Handle("logging.scope", scope)
	srv.Handle("logging.entries", func(ctx context.Context, q logging.Request) (logging.Batch, error) {
		stack, err := scope(ctx, q.Stack)
		if err != nil {
			return logging.Batch{}, err
		}
		q.Stack = stack.Stack
		if q.Limit < 1 || q.Limit > logging.MaxEntries || q.Start.IsZero() || !q.End.After(q.Start) || q.End.Sub(q.Start) > logging.MaxWindow {
			return logging.Batch{}, errors.New("invalid log window or per-source limit")
		}
		return readSources(ctx, sources, q)
	})
}

func readSources(ctx context.Context, sources logSources, q logging.Request) (logging.Batch, error) {
	ids, err := sources.Contributors(logging.Point)
	if err != nil {
		return logging.Batch{}, err
	}
	data, err := json.Marshal(q)
	if err != nil {
		return logging.Batch{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// One slot per contributor preserves discovery order for equal timestamps,
	// regardless of how long each source takes to respond.
	feeds := make([]logging.Batch, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			raw, err := sources.CallContributor(ctx, id, logging.EntriesMethod, []json.RawMessage{data})
			var entries []logging.Entry
			if err != nil || len(raw) > 2<<20 || json.Unmarshal(raw, &entries) != nil {
				feeds[i].Unavailable = []string{id}
				return
			}
			feeds[i] = sourceBatch(id, q, entries)
		})
	}
	wg.Wait()
	out := logging.Batch{Entries: []logging.Entry{}}
	for _, feed := range feeds {
		out.Unavailable = append(out.Unavailable, feed.Unavailable...)
		out.Entries = append(out.Entries, feed.Entries...)
		out.Truncated = out.Truncated || feed.Truncated
	}
	slices.SortStableFunc(out.Entries, func(a, b logging.Entry) int { return b.Time.Compare(a.Time) })
	if len(out.Entries) > 500 {
		out.Truncated = true
		out.Entries = out.Entries[:500]
	}
	return out, nil
}

// A contributor can be older than its reader. Enforce the request and assign
// the host's source identity even when the plugin ignores them.
func sourceBatch(id string, q logging.Request, entries []logging.Entry) logging.Batch {
	var batch logging.Batch
	for _, entry := range entries {
		if !q.Contains(entry.Time) || (q.MarkersOnly && entry.Marker == "") || !entry.Valid() {
			continue
		}
		if len(batch.Entries) == q.Limit {
			batch.Truncated = true
			break
		}
		entry.Source = id
		entry.Redact()
		if entry.Level == "" {
			entry.Level = "info"
		}
		batch.Entries = append(batch.Entries, entry)
	}
	return batch
}
