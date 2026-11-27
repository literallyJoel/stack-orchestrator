package overlay

import (
	"context"
	"os"
	"sort"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Orphan is an overlay whose worktrees are on disk but whose definition is not
// in the workspace settings, for example after the settings were lost.
type Orphan struct {
	ID    string               `json:"id"`
	Repos []config.OverlayRepo `json:"repos"`
	// Env is the overlay's variables, when its record kept them.
	Env map[string]string `json:"env,omitempty"`
	// Skipped names the repo folders under the overlay that are not usable
	// worktrees, such as an unmarked detached checkout.
	Skipped []string `json:"skipped"`
	// FromRecord is true when the definition was read from the overlay's saved
	// record, which also restores its steps.
	FromRecord bool `json:"fromRecord"`
}

// Orphans finds the overlays that have worktrees under the workspace's
// worktree folder but no definition in set. An overlay's saved record is used
// when it has one, so its steps come back too. Without a record, each repo
// folder on a branch or marked as a snapshot becomes a repo of the overlay.
func Orphans(ctx context.Context, root string, set config.Settings) ([]Orphan, error) {
	entries, err := os.ReadDir(worktreeRoot(root))
	if os.IsNotExist(err) {
		return []Orphan{}, nil
	}
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, o := range set.Overlays {
		known[o.ID] = true
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return nil, err
	}
	out := []Orphan{}
	for _, e := range entries {
		if !e.IsDir() || known[e.Name()] {
			continue
		}
		o := Orphan{ID: e.Name(), Repos: []config.OverlayRepo{}, Skipped: []string{}, FromRecord: false}
		if saved, ok := readRecord(root, e.Name()); ok {
			o.Repos, o.Env = saved.Repos, saved.Env
			o.FromRecord = true
			out = append(out, o)
			continue
		}
		for _, repo := range repos {
			path := WorktreePath(root, e.Name(), repo.Name)
			exists, err := linkedWorktreeExists(ctx, repo.Path, path)
			if err != nil {
				o.Skipped = append(o.Skipped, repo.Name+": "+err.Error())
				continue
			}
			if !exists {
				continue
			}
			branch := workspace.CurrentBranch(ctx, path)
			if branch == "" {
				branch = snapshotBranch(ctx, path)
			}
			if branch == "" {
				o.Skipped = append(o.Skipped, repo.Name+": detached or not a worktree")
				continue
			}
			o.Repos = append(o.Repos, config.OverlayRepo{Repo: repo.Name, Branch: branch})
		}
		if len(o.Repos) > 0 || len(o.Skipped) > 0 {
			sort.Slice(o.Repos, func(i, j int) bool { return o.Repos[i].Repo < o.Repos[j].Repo })
			out = append(out, o)
		}
	}
	return out, nil
}
