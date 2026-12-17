package coreapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// ForwardAPI serves the forward methods, for plugins that bring other users to
// the server, such as the web plugin. Each needs the forwardCalls capability.
type ForwardAPI struct {
	api *API
	// call runs a method of the server, or of a plugin, for the web caller in
	// ctx, which the plugin with the given ID forwarded.
	call func(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error)

	subscribers subscriptions
}

func NewForward(api *API, call func(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error)) *ForwardAPI {
	return &ForwardAPI{api: api, call: call}
}

func (f *ForwardAPI) Register(srv *rpc.Server) {
	srv.Handle("forward.call", f.forwardCall)
	srv.Handle("forward.watch", f.setWatching)
}

// forwardCall makes the call as the web user, whatever plugin asks.
func (f *ForwardAPI) forwardCall(ctx context.Context, user, method string, args []json.RawMessage) (json.RawMessage, error) {
	m, err := f.api.requireCapability(ctx, "forwardCalls")
	if err != nil {
		return nil, err
	}
	if user == "" {
		return nil, errors.New("a forwarded call needs the name of the user it is for")
	}
	return f.call(identity.WithCaller(ctx, identity.Web(user)), m.ID, method, args)
}

func (f *ForwardAPI) setWatching(ctx context.Context, on bool) error {
	if _, err := f.api.requireCapability(ctx, "forwardCalls"); err != nil {
		return err
	}
	f.subscribers.watch(rpc.PeerFrom(ctx), protocol.ForwardEvent, on)
	return nil
}

func (f *ForwardAPI) Publish(name string, data any) {
	f.subscribers.publish(protocol.ForwardEvent, map[string]any{"name": name, "data": data})
}
