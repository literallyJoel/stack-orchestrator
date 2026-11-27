// Package config stores the orchestrator's state. Stack definitions live in a
// folder inside the workspace, outside every repo, so they survive losing the
// app's own config directory. That directory only records which workspace to
// use.
package config

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

const (
	stateDirName  = ".orchestrator"
	settingsName  = "settings.json"
	workspaceName = "workspace.json"
)

var mu sync.Mutex

type Settings struct {
	ActiveOverlayRun *OverlayActivation  `json:"activeOverlayRun,omitempty"`
	ActiveStackID    string              `json:"activeStackId"`
	Stacks           []Stack             `json:"stacks"`
	Overlays         []Overlay           `json:"overlays"`
	ActiveOverlayID  string              `json:"activeOverlayId"`
	RepoTags         map[string][]string `json:"repoTags,omitempty"`
	OverlayTags      map[string][]string `json:"overlayTags,omitempty"`
}

func (s Settings) FindStack(id string) (Stack, error) {
	if i := slices.IndexFunc(s.Stacks, func(st Stack) bool { return st.ID == id }); i >= 0 {
		return s.Stacks[i], nil
	}
	return Stack{}, fmt.Errorf("stack %q not found", id)
}

// LookupOverlay also returns malformed legacy definitions so they can be repaired.
func (s Settings) LookupOverlay(id string) (Overlay, bool) {
	for _, o := range s.Overlays {
		if o.ID == id {
			return o, true
		}
	}
	return Overlay{}, false
}

func (s Settings) FindOverlay(id string) (Overlay, error) {
	o, ok := s.LookupOverlay(id)
	if !ok {
		return Overlay{}, fmt.Errorf("overlay %q not found", id)
	}
	return o, o.ValidatePaths()
}

// ActiveOverlay returns the active overlay when it runs over the stack with the
// given ID, or nil when that stack runs as defined.
func (s Settings) ActiveOverlay(stackID string) (*Overlay, error) {
	if s.ActiveOverlayID == "" || stackID != s.ActiveStackID {
		return nil, nil
	}
	o, err := s.FindOverlay(s.ActiveOverlayID)
	if err != nil {
		return nil, err
	}
	if run := s.ActiveOverlayRun; run != nil {
		if err := fspath.ValidateComponent(run.Generation); err != nil {
			return nil, fmt.Errorf("invalid overlay generation: %w", err)
		}
		o.Activation = run
	}
	return &o, nil
}

func (s *Settings) PutStack(st Stack) {
	if i := slices.IndexFunc(s.Stacks, func(x Stack) bool { return x.ID == st.ID }); i >= 0 {
		s.Stacks[i] = st
		return
	}
	s.Stacks = append(s.Stacks, st)
}

func (s *Settings) PutOverlay(o Overlay) {
	if i := slices.IndexFunc(s.Overlays, func(x Overlay) bool { return x.ID == o.ID }); i >= 0 {
		s.Overlays[i] = o
		return
	}
	s.Overlays = append(s.Overlays, o)
}

func (s *Settings) RemoveStack(id string) {
	s.Stacks = slices.DeleteFunc(s.Stacks, func(st Stack) bool { return st.ID == id })
	if s.ActiveStackID == id {
		s.ActiveStackID = ""
	}
}

func (s *Settings) RemoveOverlay(id string) {
	delete(s.OverlayTags, id)
	s.Overlays = slices.DeleteFunc(s.Overlays, func(o Overlay) bool { return o.ID == id })
}

type workspacePointer struct {
	WorkspaceRoot string `json:"workspaceRoot"`
}

// ReadWorkspace returns the workspace folder recorded in appDir, or "" if none.
func ReadWorkspace(appDir string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	var p workspacePointer
	err := store.ReadJSON(filepath.Join(appDir, workspaceName), &p)
	return p.WorkspaceRoot, err
}

func WriteWorkspace(appDir, root string) error {
	mu.Lock()
	defer mu.Unlock()
	return store.WriteJSON(filepath.Join(appDir, workspaceName), workspacePointer{WorkspaceRoot: root})
}

// LoadSettings reads the settings stored in the workspace. A workspace with
// no settings file yields empty settings.
func LoadSettings(root string) (Settings, error) {
	mu.Lock()
	defer mu.Unlock()
	var set Settings
	err := store.ReadJSON(settingsPath(root), &set)
	if set.Stacks == nil {
		set.Stacks = []Stack{}
	}
	return set, err
}

func UpdateSettings(root string, fn func(*Settings) error) error {
	mu.Lock()
	defer mu.Unlock()
	var set Settings
	if err := store.ReadJSON(settingsPath(root), &set); err != nil {
		return err
	}
	if err := fn(&set); err != nil {
		return err
	}
	return store.WriteJSON(settingsPath(root), set)
}

// StateDir is the workspace folder, outside every repo, that holds the
// orchestrator's settings and overlay state.
func StateDir(root string) string { return filepath.Join(root, stateDirName) }

func settingsPath(root string) string {
	return filepath.Join(StateDir(root), settingsName)
}
