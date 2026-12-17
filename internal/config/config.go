// Package config stores the orchestrator's state. Stack definitions live in a
// folder inside the workspace, outside every repo, so they survive losing the
// app's own config directory. That directory only records which workspace to
// use.
package config

import (
	"cmp"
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
	ActiveOverlayRun *OverlayActivation             `json:"activeOverlayRun,omitempty"`
	ActiveStackID    string                         `json:"activeStackId"`
	Stacks           []Stack                        `json:"stacks"`
	Overlays         []Overlay                      `json:"overlays"`
	ActiveOverlayID  string                         `json:"activeOverlayId"`
	RepoTags         map[string][]string            `json:"repoTags,omitempty"`
	OverlayTags      map[string][]string            `json:"overlayTags,omitempty"`
	CheckTags        map[string]map[string][]string `json:"checkTags,omitempty"`
	// OverlayLastActive is when each overlay was last running, in Unix seconds.
	OverlayLastActive map[string]int64 `json:"overlayLastActive,omitempty"`
	PreviousRun       *PreviousRun     `json:"previousRun,omitempty"`
	// Picks holds the plugin the user picked for each exclusive extension
	// point, by point name.
	Picks map[string]string `json:"picks,omitempty"`
}

// PreviousRun names what a stack ran from before an overlay switch.
type PreviousRun struct {
	StackID string `json:"stackId"`
	// OverlayID is "" when the stack ran from the main checkouts.
	OverlayID string `json:"overlayId"`
}

// Previous returns what the stack ran from before its latest overlay switch:
// an overlay ID, or "" for the main checkouts. ok is false when there is
// nothing to return to.
func (s Settings) Previous(stackID string) (id string, ok bool) {
	p := s.PreviousRun
	if p == nil || p.StackID != stackID || p.OverlayID == s.ActiveOverlayID {
		return "", false
	}
	return p.OverlayID, true
}

// SetRunningOverlay publishes the activation and its switch history together.
// A nil next means the stack is running from the main checkouts.
func (s *Settings) SetRunningOverlay(next *Overlay, at int64) {
	from := s.ActiveOverlayID
	s.ActiveOverlayID, s.ActiveOverlayRun = "", nil
	if next != nil {
		s.ActiveOverlayID, s.ActiveOverlayRun = next.ID, next.Activation
	}
	to := s.ActiveOverlayID
	for _, id := range []string{from, to} {
		if id == "" {
			continue
		}
		if s.OverlayLastActive == nil {
			s.OverlayLastActive = map[string]int64{}
		}
		s.OverlayLastActive[id] = at
	}
	if from != to {
		s.PreviousRun = &PreviousRun{StackID: s.ActiveStackID, OverlayID: from}
	}
}

func (s Settings) RecentOverlays() []Overlay {
	overlays := slices.Clone(s.Overlays)
	slices.SortFunc(overlays, func(a, b Overlay) int {
		if recent := cmp.Compare(s.OverlayLastActive[b.ID], s.OverlayLastActive[a.ID]); recent != 0 {
			return recent
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return overlays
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
	delete(s.CheckTags, id)
	if s.PreviousRun != nil && s.PreviousRun.StackID == id {
		s.PreviousRun = nil
	}
	s.Stacks = slices.DeleteFunc(s.Stacks, func(st Stack) bool { return st.ID == id })
	if s.ActiveStackID == id {
		s.ActiveStackID = ""
	}
}

func (s *Settings) RemoveOverlay(id string) {
	delete(s.OverlayTags, id)
	delete(s.OverlayLastActive, id)
	if s.PreviousRun != nil && s.PreviousRun.OverlayID == id {
		s.PreviousRun = nil
	}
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
	return readSettings(root)
}

func readSettings(root string) (Settings, error) {
	var set Settings
	err := store.ReadJSON(SettingsPath(root), &set)
	if set.Stacks == nil {
		set.Stacks = []Stack{}
	}
	// Older versions saved an empty ID for names without an ASCII slug.
	// Repair it consistently on reads and persist it on the next edit.
	for i, stack := range set.Stacks {
		if stack.ID != "" {
			continue
		}
		id := set.NewStackID(stack.Name)
		set.Stacks[i].ID = id
		if set.ActiveStackID == "" && set.ActiveOverlayID != "" {
			set.ActiveStackID = id
		}
		if tags, ok := set.CheckTags[""]; ok {
			set.CheckTags[id] = tags
			delete(set.CheckTags, "")
		}
		if set.PreviousRun != nil && set.PreviousRun.StackID == "" {
			set.PreviousRun.StackID = id
		}
	}
	return set, err
}

func UpdateSettings(root string, fn func(*Settings) error) error {
	mu.Lock()
	defer mu.Unlock()
	set, err := readSettings(root)
	if err != nil {
		return err
	}
	if err := fn(&set); err != nil {
		return err
	}
	return store.WriteJSON(SettingsPath(root), set)
}

// StateDir is the workspace folder, outside every repo, that holds the
// orchestrator's settings and overlay state.
func StateDir(root string) string { return filepath.Join(root, stateDirName) }

// SettingsPath is the file that holds the workspace's settings.
func SettingsPath(root string) string {
	return filepath.Join(StateDir(root), settingsName)
}
