package config

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
)

// Step is one named command an overlay runs in a repo's worktree. A step that
// names a regular file in the repo runs as a script, and anything else runs as
// a shell command line.
type Step struct {
	Name string `json:"name"`
	Run  string `json:"run"`
}

func (s Step) Runnable() bool { return strings.TrimSpace(s.Run) != "" }

func (s Step) Label() string {
	if s.Name != "" {
		return s.Name
	}
	return s.Run
}

// Steps lists the commands to run in order.
type Steps []Step

// OverlayRepo is one repo an overlay uses: the branch its worktree is on, and
// the steps to run before and after the overlay is activated, in order.
type OverlayRepo struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Pre    Steps  `json:"pre,omitempty"`
	Post   Steps  `json:"post,omitempty"`
}

// Overlay is a set of repo branches laid over the base stack. Activating it
// points the services built from or mounting those repos at its worktrees,
// and rebuilds only those services. The base stack itself is never changed.
type Overlay struct {
	Activation *OverlayActivation `json:"-"`
	ID         string             `json:"id"`
	Repos      []OverlayRepo      `json:"repos"`
	// Env is added to the environment of the overlay's steps and of every
	// compose command run while it is active. It overrides the shell.
	Env map[string]string `json:"env,omitempty"`
	// Annotations is data plugins attach to the overlay, by key
	// (<plugin id>.<name>). Each value matches the schema in the manifest of
	// the plugin that owns the key.
	Annotations map[string]json.RawMessage `json:"annotations,omitempty"`
	// Temporary marks a one-off overlay, made to look at a branch and then torn
	// down. It is nil for an overlay that is kept.
	Temporary *TemporaryOverlay `json:"temporary,omitempty"`
}

// TemporaryOverlay records what a one-off overlay needs to clean up after itself.
type TemporaryOverlay struct {
	// ReturnTo is the run to go back to when the overlay ends: an overlay ID, or
	// "" for the main checkouts.
	ReturnTo string `json:"returnTo"`
}

func (o Overlay) HasRepo(name string) bool {
	return slices.ContainsFunc(o.Repos, func(repo OverlayRepo) bool { return repo.Repo == name })
}

// ValidatePaths checks overlay data before its names are used in filesystem operations.
func (o Overlay) ValidatePaths() error {
	if err := fspath.ValidateComponent(o.ID); err != nil {
		return fmt.Errorf("overlay ID: %w", err)
	}
	for _, r := range o.Repos {
		if err := fspath.ValidateComponent(r.Repo); err != nil {
			return fmt.Errorf("overlay repository: %w", err)
		}
	}
	return nil
}

// OverlayActivation identifies the immutable Compose override and service list
// published by the last successful activation.
type OverlayActivation struct {
	Generation string   `json:"generation"`
	Services   []string `json:"services"`
}
