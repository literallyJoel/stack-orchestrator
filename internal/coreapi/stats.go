package coreapi

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
)

// StatsAPI serves the stats methods, and sends each sample to the plugins
// watching.
type StatsAPI struct {
	api      *API
	snapshot func(ctx context.Context, stackID string) (stats.Snapshot, error)
	// watch starts or stops a watcher, which also stops when done closes.
	watch func(done <-chan struct{}, on bool)

	subscribers subscriptions
}

func NewStats(api *API, snapshot func(context.Context, string) (stats.Snapshot, error), watch func(done <-chan struct{}, on bool)) *StatsAPI {
	return &StatsAPI{api: api, snapshot: snapshot, watch: watch}
}

func (a *StatsAPI) Register(srv *rpc.Server) {
	srv.Handle("stats.snapshot", a.getSnapshot)
	srv.Handle("stats.watch", a.setWatching)
}

func (a *StatsAPI) getSnapshot(ctx context.Context, stackID string) (stats.Snapshot, error) {
	if err := a.api.RequireCapability(ctx, "stats"); err != nil {
		return stats.Snapshot{}, err
	}
	return a.snapshot(ctx, stackID)
}

func (a *StatsAPI) setWatching(ctx context.Context, on bool) error {
	if err := a.api.RequireCapability(ctx, "stats"); err != nil {
		return err
	}
	peer := rpc.PeerFrom(ctx)
	a.subscribers.watch(peer, stats.SampleEvent, on)
	a.watch(peer.Done(), on)
	return nil
}

func (a *StatsAPI) Publish(snap stats.Snapshot) {
	a.subscribers.publish(stats.SampleEvent, snap)
}
