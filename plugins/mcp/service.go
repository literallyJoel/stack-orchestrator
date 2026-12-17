package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
)

const (
	keychainService = "Stack Orchestrator MCP"
	keychainAccount = "default"
)

// Service serves the plugin's mcp.* methods and runs the MCP server agents
// connect to, over HTTP when the connection is on, and relayed through
// clients for agents on their machines.
type Service struct {
	p     *pluginsdk.Plugin
	tools toolList

	// changes serializes operations that update both the connection and its saved settings.
	changes sync.Mutex
	mu      sync.Mutex
	server  *mcpserver.Endpoint
	agents  *mcpserver.Server
}

func newService(p *pluginsdk.Plugin) *Service {
	s := &Service{p: p}
	// Sessions and approvals survive listener restarts and relay-only use.
	s.agents = &mcpserver.Server{Tools: s.tools.get, Approve: s.approve, Call: s.call, Confirm: s.confirmFor}
	return s
}

// Status is the agent connection as the app shows it.
type Status struct {
	Enabled  bool    `json:"enabled"`
	Running  bool    `json:"running"`
	URL      string  `json:"url"`
	HasToken bool    `json:"hasToken"`
	Targets  Targets `json:"targets"`
	Agents   []Agent `json:"agents"`
}

type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Path is the config file the agent reads on this machine. State is whether
	// it and the agent's managed home both list the server as this plugin serves
	// it now; when they differ, it is Stale.
	Path    string            `json:"path"`
	State   agentconfig.State `json:"state"`
	Problem string            `json:"problem,omitempty"`
}

func (s *Service) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.server != nil
}

func (s *Service) Status() (Status, error) {
	st, err := s.loadState()
	if err != nil {
		return Status{}, err
	}
	token, err := keychain.Load(keychainService, keychainAccount)
	hasToken := err == nil && token != ""
	current := agentconfig.Entry{URL: mcpserver.URL(st.Port), Token: token}
	agents := []Agent{}
	for _, a := range agentconfig.Agents(agentconfig.ServerName) {
		ag := Agent{ID: a.ID, Name: a.Own.Name, Path: a.Own.Path}
		own, err := a.Own.State(current)
		managed, err2 := a.Managed(s.p.AppDir()).State(current)
		ag.State = own
		if own != managed {
			ag.State = agentconfig.Stale
		}
		if err := errors.Join(err, err2); err != nil {
			ag.Problem = err.Error()
		}
		agents = append(agents, ag)
	}
	return Status{
		Enabled:  st.Enabled,
		Running:  s.running(),
		URL:      mcpserver.URL(st.Port),
		HasToken: hasToken,
		Targets:  st.Targets,
		Agents:   agents,
	}, nil
}

// Enable creates the access token if needed and starts the server.
func (s *Service) Enable() error {
	s.changes.Lock()
	defer s.changes.Unlock()
	return s.enable()
}

func (s *Service) enable() error {
	st, err := s.loadState()
	if err != nil {
		return err
	}
	if !st.Enabled {
		if err := s.cleanDisconnected(&st); err != nil {
			return err
		}
	}
	if err := s.start(st.Port); err != nil {
		return err
	}
	if !st.Enabled {
		st.Enabled = true
		if err := s.saveState(st); err != nil {
			s.stop()
			return err
		}
	}
	s.changed()
	return nil
}

func (s *Service) changed() {
	st, err := s.Status()
	if err == nil {
		err = s.p.Emit("changed", st)
	}
	if err != nil {
		slog.Warn("A change to the agent connection could not be sent", "err", err)
	}
}

// Disable stops the server and removes it from every agent config it was written into.
func (s *Service) Disable() error {
	s.changes.Lock()
	defer s.changes.Unlock()
	s.stop()
	defer s.changed()
	st, err := s.loadState()
	if err != nil {
		return err
	}
	st.Enabled = false
	st.Pending = st.tracked().Agents
	st.Targets = Targets{}
	if err := s.saveState(st); err != nil {
		return err
	}
	return s.cleanDisconnected(&st)
}

// resume starts the server at launch if it was enabled. A failure is logged and
// the plugin carries on without it.
func (s *Service) resume() {
	s.changes.Lock()
	defer s.changes.Unlock()
	st, err := s.loadState()
	if err != nil {
		slog.Warn("The agent connection's settings could not be read", "err", err)
		return
	}
	if !st.Enabled {
		if err := s.cleanDisconnected(&st); err != nil {
			slog.Warn("Disconnected agent configs still need cleanup", "err", err)
		}
		return
	}
	if err := s.start(st.Port); err != nil {
		slog.Warn("The server did not start", "err", err)
		return
	}
	// The connected agents' configs are written again, so an entry left with an
	// old address or token, or edited since, works again.
	if _, err := s.apply(st.Targets); err != nil {
		slog.Warn("Agent configs were not updated", "err", err)
	}
}

func (s *Service) token() (string, error) {
	return keychain.LoadOrCreate(keychainService, keychainAccount, mcpserver.NewToken)
}

func (s *Service) entry(port int) (agentconfig.Entry, error) {
	tok, err := s.token()
	if err != nil {
		return agentconfig.Entry{}, err
	}
	return agentconfig.Entry{URL: mcpserver.URL(port), Token: tok}, nil
}

func (s *Service) start(port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		return nil
	}
	token, err := s.token()
	if err != nil {
		return err
	}
	var listener *mcpserver.Endpoint
	listener, err = mcpserver.Listen(port, mcpserver.HTTPHandler(token, s.agents.Dispatch, s.agents.Stream), func(err error) {
		s.mu.Lock()
		if s.server == listener {
			s.server = nil
		}
		s.mu.Unlock()
		slog.Warn("The server stopped", "err", err)
		s.changed()
	})
	s.server = listener
	return err
}

// Relay serves an MCP request that a client received from an agent on its
// machine. The client checked the agent's token; the tools, approvals,
// confirmations and activity log apply as for agents on this machine, whether
// or not the HTTP server is on.
func (s *Service) Relay(ctx context.Context, req mcpserver.Request) (mcpserver.Response, error) {
	return s.agents.Dispatch(ctx, req)
}

func (s *Service) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		_ = s.server.Close()
		s.server = nil
	}
}

func (s *Service) approve(ctx context.Context, client string, t mcpserver.Tool, summary string) bool {
	var approved bool
	if err := s.p.Core.Call(ctx, "tools.approve", &approved, client, t.Name, t.Badge, summary); err != nil {
		slog.Warn("An approval could not be asked for", "tool", t.Name, "err", err)
		return false
	}
	return approved
}

// call has the core run the tool as the agent, which also records it in the
// audit log.
func (s *Service) call(ctx context.Context, client, tool string, args map[string]any) (json.RawMessage, error) {
	var result json.RawMessage
	err := s.p.Core.Call(ctx, "tools.call", &result, client, tool, args)
	return result, err
}

// Audit returns the most recent tool calls agents made, newest first, from the
// core's audit log.
func (s *Service) Audit(ctx context.Context, limit int) (json.RawMessage, error) {
	var entries json.RawMessage
	err := s.p.Core.Call(ctx, "tools.audit", &entries, limit)
	return entries, err
}
