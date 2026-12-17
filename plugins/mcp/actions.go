package main

import (
	"fmt"
	"log/slog"

	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
)

type Action struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Interrupts  bool   `json:"interrupts"`
	Ask         bool   `json:"ask"`
}

// confirmFor says whether an action asks the user first. The user's choice wins;
// otherwise the tool's default decides, which a plugin may set.
func (s *Service) confirmFor(t mcpserver.Tool) bool {
	st, err := s.loadState()
	if err != nil {
		// The user's choices cannot be read, so ask rather than risk not asking.
		return true
	}
	return st.asks(t)
}

func (st State) asks(t mcpserver.Tool) bool {
	if v, ok := st.Confirm[t.Name]; ok {
		return v
	}
	return t.AskFirst
}

// Actions lists the actions an agent can take, other than read-only ones, with
// whether each asks first.
func (s *Service) Actions() ([]Action, error) {
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	out := []Action{}
	for _, t := range s.tools.get() {
		if t.Badge == mcpserver.Read {
			continue
		}
		out = append(out, Action{Name: t.Name, Description: t.Description, Interrupts: t.Badge == mcpserver.Interrupting, Ask: st.asks(t)})
	}
	return out, nil
}

// SetConfirmation chooses whether an action asks the user before it runs.
// Read-only actions never ask, so they cannot be changed.
func (s *Service) SetConfirmation(name string, ask bool) error {
	s.changes.Lock()
	defer s.changes.Unlock()
	var found *mcpserver.Tool
	tools := s.tools.get()
	for i := range tools {
		if tools[i].Name == name {
			found = &tools[i]
		}
	}
	if found == nil {
		return fmt.Errorf("there is no action called %s", name)
	}
	if found.Badge == mcpserver.Read {
		return fmt.Errorf("%s only reads, so it never asks", name)
	}
	st, err := s.loadState()
	if err != nil {
		return err
	}
	st.Confirm[name] = ask
	if err := s.saveState(st); err != nil {
		return err
	}
	s.actionsChanged()
	return nil
}

func (s *Service) actionsChanged() {
	if err := s.p.Emit("actions", nil); err != nil {
		slog.Warn("Could not notify clients of the change to agent actions", "err", err)
	}
}
