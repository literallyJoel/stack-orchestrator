package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
)

const (
	// clientMcpName is how agents on this computer list the app's MCP server,
	// apart from a server's own, which is listed as stack-orchestrator.
	clientMcpName = "stack-orchestrator-client"
	defaultPort   = 47138
	changedEvent  = "relayChanged"

	// tokenName is the plugin's keychain entry for the relay's credential.
	tokenName = "token"
)

// caller is how the relay reaches the app: its desktop API, including
// server.call, which sends a request on to the connected server.
type caller interface {
	Call(ctx context.Context, method string, result any, args ...any) error
}

// Service runs an MCP server on this computer for the agents here, such as
// those in an agent app, and relays their requests to whichever server the
// app is connected to. The server's tools, approvals and activity log apply,
// as for agents on the server's own machine.
type Service struct {
	app     caller
	emit    func(name string, data any) error
	dataDir string

	changes sync.Mutex
	mu      sync.Mutex
	server  *mcpserver.Endpoint
	token   string
	problem string
}

type state struct {
	Port   int      `json:"port"`
	Agents []string `json:"agents"`
	Manual bool     `json:"manual,omitempty"`
	Remove []string `json:"remove,omitempty"`
}

type RelayAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Path is the config file the agent reads on this computer.
	Path     string            `json:"path"`
	State    agentconfig.State `json:"state"`
	Selected bool              `json:"selected"`
	Problem  string            `json:"problem,omitempty"`
}

type RelayStatus struct {
	Manual  bool         `json:"manual"`
	Running bool         `json:"running"`
	URL     string       `json:"url"`
	Agents  []RelayAgent `json:"agents"`
	Problem string       `json:"problem,omitempty"`
}

func (s *Service) statePath() string { return filepath.Join(s.dataDir, "relay.json") }

func (s *Service) load() (state, error) {
	st := state{Port: defaultPort, Agents: []string{}}
	if err := store.ReadJSON(s.statePath(), &st); err != nil {
		return st, err
	}
	if st.Port == 0 {
		st.Port = defaultPort
	}
	return st, nil
}

func (s *Service) RelayStatus() (RelayStatus, error) {
	st, err := s.load()
	if err != nil {
		return RelayStatus{}, err
	}
	s.mu.Lock()
	running, tok, problem := s.server != nil, s.token, s.problem
	s.mu.Unlock()
	entry := agentconfig.Entry{URL: mcpserver.URL(st.Port), Token: tok}
	out := RelayStatus{Manual: st.Manual, Running: running, URL: entry.URL, Problem: problem, Agents: []RelayAgent{}}
	for _, a := range agentconfig.Agents(clientMcpName) {
		ag := RelayAgent{ID: a.ID, Name: a.Own.Name, Path: a.Own.Path, Selected: slices.Contains(st.Agents, a.ID)}
		state, err := a.Own.State(entry)
		ag.State = state
		if err != nil {
			ag.Problem = err.Error()
		}
		out.Agents = append(out.Agents, ag)
	}
	return out, nil
}

// RelayApply connects exactly these agents on this computer to the app's MCP
// server, writing it into their configs and removing it from the others'. The
// server runs while an agent is selected or manual connections are enabled.
func (s *Service) RelayApply(ctx context.Context, agents []string, manual bool) ([]agentconfig.Change, error) {
	s.changes.Lock()
	defer s.changes.Unlock()
	defer s.changed()
	if err := agentconfig.Validate(agents); err != nil {
		return nil, err
	}
	st, err := s.load()
	if err != nil {
		return nil, err
	}
	return s.apply(ctx, st, agents, manual)
}

// apply records the requested configuration and pending removals before
// changing any config files. An interrupted update can be resumed at launch.
func (s *Service) apply(ctx context.Context, st state, agents []string, manual bool) ([]agentconfig.Change, error) {
	var remove []string
	configs := agentconfig.Agents(clientMcpName)
	for _, a := range configs {
		if !slices.Contains(agents, a.ID) && (slices.Contains(st.Agents, a.ID) || slices.Contains(st.Remove, a.ID)) {
			remove = append(remove, a.ID)
		}
	}
	st.Agents, st.Manual, st.Remove = append([]string{}, agents...), manual, remove
	if err := s.save(st); err != nil {
		return nil, err
	}
	changes := []agentconfig.Change{}
	var errs []error
	if manual || len(agents) > 0 {
		if err := s.start(ctx, st.Port); err != nil {
			return nil, err
		}
	} else {
		s.stop()
	}
	s.mu.Lock()
	entry := agentconfig.Entry{URL: mcpserver.URL(st.Port), Token: s.token}
	s.mu.Unlock()
	st.Remove = nil
	for _, a := range configs {
		var ch agentconfig.Change
		var err error
		if slices.Contains(agents, a.ID) {
			ch, err = a.Own.Apply(entry)
		} else if slices.Contains(remove, a.ID) {
			ch, err = a.Own.Remove()
		} else {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Own.Name, err))
			if slices.Contains(remove, a.ID) {
				st.Remove = append(st.Remove, a.ID)
			}
			continue
		}
		changes = append(changes, ch)
	}
	if err := s.save(st); err != nil {
		errs = append(errs, err)
	}
	return changes, errors.Join(errs...)
}

func (s *Service) save(st state) error {
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return err
	}
	return store.WriteJSONFile(s.statePath(), st, 0o600)
}

// RelayToken returns the loopback relay's credential for a manual MCP
// connection, for the user to copy.
func (s *Service) RelayToken() (string, error) {
	s.mu.Lock()
	token, running := s.token, s.server != nil
	s.mu.Unlock()
	if !running || token == "" {
		return "", errors.New("enable the local MCP server first")
	}
	return token, nil
}

// resume starts the server at launch if agents are connected, and writes their
// configs again in case the token or port changed.
func (s *Service) resume(ctx context.Context) {
	s.changes.Lock()
	defer s.changes.Unlock()
	defer s.changed()
	st, err := s.load()
	if err != nil {
		slog.Error("The agent connections on this computer could not be read", "err", err)
		return
	}
	if !st.Manual && len(st.Agents) == 0 && len(st.Remove) == 0 {
		return
	}
	if _, err := s.apply(ctx, st, st.Agents, st.Manual); err != nil {
		slog.Error("The agents on this computer could not be connected", "err", err)
	}
}

func (s *Service) changed() {
	st, err := s.RelayStatus()
	if err == nil {
		err = s.emit(changedEvent, st)
	}
	if err != nil {
		slog.Warn("Could not send a change to the local agent connections", "err", err)
	}
}

func (s *Service) start(ctx context.Context, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		return nil
	}
	tok, err := s.loadToken(ctx)
	if err != nil {
		return err
	}
	var srv *mcpserver.Endpoint
	srv, err = mcpserver.Listen(port, mcpserver.HTTPHandler(tok, s.relay, nil), func(err error) {
		s.mu.Lock()
		if s.server == srv {
			s.server = nil
			s.problem = "stopped: " + err.Error()
		}
		s.mu.Unlock()
		s.changed()
	})
	if err != nil {
		s.problem = err.Error()
		return err
	}
	s.server, s.token, s.problem = srv, tok, ""
	return nil
}

// loadToken returns the credential kept in the plugin's keychain, making one
// the first time.
func (s *Service) loadToken(ctx context.Context) (string, error) {
	var token *string
	if err := s.app.Call(ctx, "keychain.get", &token, tokenName); err != nil {
		return "", err
	}
	if token != nil && *token != "" {
		return *token, nil
	}
	created := mcpserver.NewToken()
	if err := s.app.Call(ctx, "keychain.set", nil, tokenName, created); err != nil {
		return "", err
	}
	return created, nil
}

func (s *Service) stop() {
	s.mu.Lock()
	srv := s.server
	s.server, s.token, s.problem = nil, "", ""
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// relay passes an agent's request to the connected server's mcp.Relay.
func (s *Service) relay(ctx context.Context, req mcpserver.Request) (mcpserver.Response, error) {
	var resp mcpserver.Response
	err := s.app.Call(ctx, "server.call", &resp, "mcp.Relay", []any{req})
	return resp, err
}
