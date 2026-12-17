package main

import (
	"maps"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/literallyJoel/stack-orchestrator/plugins/internal/stackstate"
)

const maxHistory = 50

// Service.mu protects both the history file and the running jobs.
type history struct{ path string }

type rollouts map[string]attempts

// Attempts are newest first. Failed attempts never replace the running stack.
type attempts []record

type record struct {
	Rollout
	// An ordinary build or an overlay can change the images between
	// deployments. Only a matching snapshot identifies the rollback ref.
	Images map[string]string `json:"images,omitempty"`
}

func (past attempts) successes() (current, previous *Rollout) {
	for i := range past {
		if past[i].Status != succeeded {
			continue
		}
		if current == nil {
			current = &past[i].Rollout
		} else if len(past[i].Images) > 0 && maps.Equal(past[i].Images, current.Previous) {
			return current, &past[i].Rollout
		}
	}
	return current, nil
}

func (past attempts) list() []Rollout {
	out := make([]Rollout, len(past))
	for i := range past {
		out[i] = past[i].Rollout
	}
	return out
}

func (h *history) upgrade(appDir string) error {
	all, err := h.read()
	if err != nil {
		return err
	}
	if changed, err := stackstate.Upgrade(appDir, all); err != nil || !changed {
		return err
	}
	return store.WriteJSON(h.path, all)
}

func (h *history) add(key string, r record) error {
	all, err := h.read()
	if err != nil {
		return err
	}
	past := append(attempts{r}, all[key]...)
	all[key] = past[:min(len(past), maxHistory)]
	return store.WriteJSON(h.path, all)
}

func (h *history) read() (rollouts, error) {
	all := rollouts{}
	err := store.ReadJSON(h.path, &all)
	return all, err
}
