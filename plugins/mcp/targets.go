package main

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
)

const defaultPort = 47137

// State is what the plugin remembers about the agent connection. The token is
// not here; it is in the keychain.
type State struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
	// Targets are the agents whose config the server was written into.
	Targets Targets `json:"connected"`
	// Configs added by an incomplete Apply are removed or rewritten on retry, disable, or restart.
	Pending []string `json:"pending,omitempty"`
	// Confirm holds the user's choice for each action that is not read-only:
	// true asks before it runs. An action missing here uses its default. The
	// choices are saved by tool name, so they outlive a plugin's updates.
	Confirm map[string]bool `json:"confirm,omitempty"`
}

// Targets name the agents connected to the server, by id. A connected agent
// has the server in the config it reads on this machine, so every tool that
// runs it sees the server, and in its managed home, for the runs the app starts.
type Targets struct {
	Agents []string `json:"agents"`
}

func (s *Service) targets(t Targets) []agentconfig.Registration {
	var out []agentconfig.Registration
	for _, a := range agentconfig.Agents(agentconfig.ServerName) {
		if slices.Contains(t.Agents, a.ID) {
			out = append(out, a.Own, a.Managed(s.p.AppDir()))
		}
	}
	return out
}

func (s *Service) statePath() string { return filepath.Join(s.p.DataDir(), "state.json") }

func (s *Service) loadState() (State, error) {
	st := State{Port: defaultPort}
	if err := store.ReadJSON(s.statePath(), &st); err != nil {
		return State{}, err
	}
	if st.Confirm == nil {
		st.Confirm = map[string]bool{}
	}
	if st.Targets.Agents == nil {
		st.Targets.Agents = []string{}
	}
	return st, nil
}

func (s *Service) saveState(st State) error {
	return store.WriteJSON(s.statePath(), st)
}

func (st State) tracked() Targets {
	return Targets{Agents: append(slices.Clone(st.Targets.Agents), st.Pending...)}
}

// Preview returns what applying targets would write, without writing it. Tokens
// are never shown.
func (s *Service) Preview(targets Targets) ([]agentconfig.Change, error) {
	if err := agentconfig.Validate(targets.Agents); err != nil {
		return nil, err
	}
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	out := []agentconfig.Change{}
	for _, t := range s.targets(targets) {
		out = append(out, t.Preview(agentconfig.Entry{URL: mcpserver.URL(st.Port)}))
	}
	return out, nil
}

// Apply writes the server into exactly the chosen targets. Targets that were
// written before and are no longer chosen are removed.
func (s *Service) Apply(targets Targets) ([]agentconfig.Change, error) {
	s.changes.Lock()
	defer s.changes.Unlock()
	return s.apply(targets)
}

func (s *Service) apply(targets Targets) ([]agentconfig.Change, error) {
	if err := agentconfig.Validate(targets.Agents); err != nil {
		return nil, err
	}
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	if !st.Enabled {
		return nil, errors.New("turn the agent connection on first")
	}
	e, err := s.entry(st.Port)
	if err != nil {
		return nil, err
	}
	changes, err := s.writeTargets(st, targets, e)
	if err == nil {
		s.changed()
	}
	return changes, err
}

func (s *Service) writeTargets(st State, targets Targets, e agentconfig.Entry) ([]agentconfig.Change, error) {
	tracked := st.tracked()
	for _, agent := range targets.Agents {
		if !slices.Contains(st.Targets.Agents, agent) && !slices.Contains(st.Pending, agent) {
			st.Pending = append(st.Pending, agent)
		}
	}
	if len(st.Pending) > 0 {
		if err := s.saveState(st); err != nil {
			return nil, err
		}
	}
	changes, err := s.remove(tracked, targets)
	if err != nil {
		return nil, err
	}
	for _, t := range s.targets(targets) {
		c, err := t.Apply(e)
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	st.Targets = targets
	st.Pending = nil
	if err := s.saveState(st); err != nil {
		return nil, err
	}
	return changes, nil
}

func (s *Service) Connect(agent string) ([]agentconfig.Change, error) {
	s.changes.Lock()
	defer s.changes.Unlock()
	if err := agentconfig.Validate([]string{agent}); err != nil {
		return nil, err
	}
	if err := s.enable(); err != nil {
		return nil, err
	}
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	targets := st.Targets
	if !slices.Contains(targets.Agents, agent) {
		targets.Agents = append(targets.Agents, agent)
	}
	return s.apply(targets)
}

func (s *Service) cleanDisconnected(st *State) error {
	if len(st.Pending) == 0 {
		return nil
	}
	if _, err := s.remove(Targets{Agents: st.Pending}, Targets{}); err != nil {
		return err
	}
	st.Pending = nil
	return s.saveState(*st)
}

func (s *Service) remove(before, keep Targets) ([]agentconfig.Change, error) {
	kept := map[string]bool{}
	for _, t := range s.targets(keep) {
		kept[t.Path] = true
	}
	out := []agentconfig.Change{}
	for _, t := range s.targets(before) {
		if kept[t.Path] {
			continue
		}
		c, err := t.Remove()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
