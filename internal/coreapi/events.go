package coreapi

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

const OverlayCreatedEvent = "overlay.created"

// OverlayCreated is the data of OverlayCreatedEvent: the new overlay's ID and
// the caller who created it.
type OverlayCreated struct {
	ID     string          `json:"id"`
	Caller identity.Caller `json:"caller"`
}

// EventsAPI gives each plugin a replaceable set of event names.
type EventsAPI struct {
	api         *API
	subscribers subscriptions
}

func NewEvents(api *API) *EventsAPI {
	return &EventsAPI{api: api}
}

func (e *EventsAPI) Register(srv *rpc.Server) {
	srv.Handle("events.watch", e.setWatching)
}

func (e *EventsAPI) setWatching(ctx context.Context, names []string) error {
	if _, err := e.api.requireCapability(ctx, "events"); err != nil {
		return err
	}
	e.subscribers.replace(rpc.PeerFrom(ctx), names)
	return nil
}

func (e *EventsAPI) Publish(name string, data any) {
	e.subscribers.publish(name, data)
}
