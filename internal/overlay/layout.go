package overlay

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// WorktreeDirName is the folder under the workspace root that holds every
// overlay's worktrees, at <WorktreeDirName>/<overlay id>/<repo>. It is hidden, so
// discovery never takes a worktree for a repo.
const WorktreeDirName = ".worktrees"

func worktreeRoot(root string) string { return filepath.Join(root, WorktreeDirName) }

func Dir(root, overlayID string) string { return filepath.Join(worktreeRoot(root), overlayID) }

func WorktreePath(root, overlayID, repo string) string {
	return filepath.Join(Dir(root, overlayID), repo)
}

func RepoWorktrees(root string, overlay config.Overlay) []workspace.Repo {
	repos := make([]workspace.Repo, 0, len(overlay.Repos))
	for _, r := range overlay.Repos {
		repos = append(repos, workspace.Repo{Name: r.Repo, Path: WorktreePath(root, overlay.ID, r.Repo)})
	}
	return repos
}

// OwnerOf returns the overlay a worktree path belongs to, or "" when the
// worktree was not made for an overlay.
func OwnerOf(root, path string) string {
	base := worktreeRoot(root)
	rel, ok := fspath.Relative(path, base)
	if !ok {
		rel, ok = fspath.Relative(fspath.Real(path), fspath.Real(base))
	}
	if !ok || rel == "." {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return first
}

func overridePath(root string, o config.Overlay) string {
	if o.Activation != nil {
		return filepath.Join(config.StateDir(root), "overlays", "runs", o.Activation.Generation+".yml")
	}
	return filepath.Join(config.StateDir(root), "overlays", o.ID+".override.yml")
}

func clearActivation(root string, o config.Overlay) error {
	paths := []string{overridePath(root, o)}
	if o.Activation == nil {
		paths = append(paths, servicesPath(root, o.ID))
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// servicesPath is the record of the services an overlay recreated when it was
// activated, so deactivating it can restore them.
func servicesPath(root, overlayID string) string {
	return filepath.Join(config.StateDir(root), "overlays", overlayID+".services.json")
}
