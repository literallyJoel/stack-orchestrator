package host

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// live is a running plugin: its manifest and the stream to call it on.
type live struct {
	m    *manifest.Manifest
	peer *rpc.Peer
}

// Call delivers a call to the plugin named by the method's "<id>.<Method>",
// and returns its result or error unchanged (protocol.md, "Calls and
// routing"). A plugin may only call itself and the plugins its manifest lists
// in dependencies. It serves as the rpc.Forwarder of the server's own and the
// plugins' calls.
func (s *Supervisor) Call(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
	return s.route(ctx, method, args, func(m *manifest.Manifest) bool {
		return slices.ContainsFunc(s.part.methods(m), func(x manifest.Method) bool { return x.Name == method })
	})
}

// CallTool delivers an agent's call of an MCP tool the plugin declares in
// mcp.tools, as a request named after the tool whose one parameter is the
// tool's input (protocol.md, "Calls and routing").
func (s *Supervisor) CallTool(ctx context.Context, tool string, input map[string]any) (json.RawMessage, error) {
	if input == nil {
		input = map[string]any{}
	}
	arg, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return s.route(ctx, tool, []json.RawMessage{arg}, func(m *manifest.Manifest) bool {
		return m.MCP != nil && slices.ContainsFunc(m.MCP.Tools, func(x manifest.Tool) bool { return x.Name == tool })
	})
}

// RunningManifests returns the manifests of the running plugins, by ID.
func (s *Supervisor) RunningManifests() []*manifest.Manifest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*manifest.Manifest, 0, len(s.live))
	for _, l := range s.live {
		out = append(out, l.m)
	}
	slices.SortFunc(out, func(a, b *manifest.Manifest) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// route forwards a call to the plugin named by the method's prefix, if offered
// says the running plugin lists the method.
func (s *Supervisor) route(ctx context.Context, method string, args []json.RawMessage, offered func(*manifest.Manifest) bool) (json.RawMessage, error) {
	id, _, found := strings.Cut(method, ".")
	callerID := identity.CallerFrom(ctx).PluginID()
	s.mu.Lock()
	target, running := s.live[id]
	status, started := s.status[id]
	caller := s.live[callerID]
	s.mu.Unlock()

	if !found || !started && !s.installed(id) {
		return nil, &rpc.Error{Code: rpc.CodeMethodNotFound, Message: "the server has no method " + method}
	}
	if !started {
		// Installed but not started since the server did, such as a disabled
		// plugin: not running, as protocol.md says, rather than unknown.
		status.State = Stopped
	}
	if callerID != "" && callerID != id && (caller == nil || !dependsOn(caller.m, id)) {
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s has not declared a dependency on %s", callerID, id)}
	}
	if !running {
		data, _ := json.Marshal(map[string]any{"plugin": id, "state": status.State})
		return nil, &rpc.Error{Code: rpc.CodeNotRunning, Message: fmt.Sprintf("%s is not running (%s)", id, status.State), Data: data}
	}
	if !offered(target.m) {
		return nil, &rpc.Error{Code: rpc.CodeMethodNotFound, Message: "the plugin has no method " + method}
	}
	return target.call(ctx, method, args)
}

// installed reports whether a plugin with this ID is in the store.
func (s *Supervisor) installed(id string) bool {
	st, err := s.store.State()
	_, ok := st[id]
	return err == nil && ok
}

// call sends the plugin a request and returns its result or error unchanged.
func (l *live) call(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
	params := make([]any, len(args))
	for i, a := range args {
		params[i] = a
	}
	var result json.RawMessage
	err := l.peer.Call(ctx, method, &result, params...)
	return result, err
}

func dependsOn(m *manifest.Manifest, id string) bool {
	return slices.Contains(m.Dependencies.Required, id) || slices.Contains(m.Dependencies.Optional, id)
}

// forwardEvent broadcasts an event the plugin sent, if its name is the
// plugin's own.
func (s *Supervisor) forwardEvent(id string, name string, data json.RawMessage) {
	if !strings.HasPrefix(name, id+".") {
		s.log.Warn("Event dropped: a plugin's events start with its ID", "plugin", id, "event", name)
		return
	}
	s.emit(name, data)
}

// setLive records the plugin as running, or as no longer when l is nil.
func (s *Supervisor) setLive(id string, l *live) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l == nil {
		delete(s.live, id)
	} else {
		s.live[id] = l
	}
	if s.part == ServerPart {
		s.setAvailable(id, l != nil)
	}
}
