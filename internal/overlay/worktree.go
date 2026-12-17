package overlay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plural"
	"github.com/literallyJoel/stack-orchestrator/internal/slug"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// ID returns the overlay identifier for a name, or an error when the name has
// no usable characters.
func ID(name string) (string, error) {
	id := slug.Slug(name)
	if id == "" {
		return "", errors.New("overlay name needs at least one letter or number")
	}
	if err := fspath.ValidateComponent(id); err != nil {
		return "", err
	}
	return id, nil
}

type RepoStatus struct {
	Repo     string                     `json:"repo"`
	Branch   string                     `json:"branch"`
	Path     string                     `json:"path"`
	Exists   bool                       `json:"exists"`
	Snapshot bool                       `json:"snapshot,omitempty"`
	Landing  workspace.Landing          `json:"landing"`
	Changed  int                        `json:"changed"`
	Preview  *workspace.CheckoutPreview `json:"preview,omitempty"`
	Error    string                     `json:"error,omitempty"`
}

func linkedWorktreeExists(ctx context.Context, repo, path string) (bool, error) {
	err := workspace.RequireLinkedWorktree(ctx, repo, path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func Status(ctx context.Context, root string, o config.Overlay) []RepoStatus {
	out := make([]RepoStatus, len(o.Repos))
	workspace.ReadRepos(len(o.Repos), func(i int) {
		r := o.Repos[i]
		st := RepoStatus{Repo: r.Repo, Branch: r.Branch, Path: WorktreePath(root, o.ID, r.Repo)}
		repo := workspace.RepoPath(root, r.Repo)
		exists, err := linkedWorktreeExists(ctx, repo, st.Path)
		st.Exists = exists
		if err != nil {
			st.Error = err.Error()
		} else if exists {
			if s := workspace.InspectCheckout(ctx, workspace.Repo{Name: r.Repo, Path: st.Path}); s.Error != "" {
				st.Error = s.Error
			} else {
				st.Preview = workspace.PreviewChanges(ctx, s)
				if st.Preview != nil {
					st.Changed = st.Preview.Changed
				}
				st.Snapshot = s.Branch == "" && workspace.SnapshotRef(ctx, repo, r.Branch) != ""
				if s.Branch != "" {
					st.Branch = s.Branch
					st.Landing = workspace.BranchLanding(ctx, repo, s.Branch)
				}
			}
		}
		out[i] = st
	})
	return out
}

// Git keeps a missing worktree's path and branch reserved until it is
// pruned. Default branch snapshots only need the path.
func CheckWorktree(ctx context.Context, root, overlayID, name, branch string) error {
	repo := workspace.RepoPath(root, name)
	worktrees, err := workspace.ListWorktrees(ctx, repo)
	if err != nil {
		return err
	}
	target := fspath.Real(WorktreePath(root, overlayID, name))
	for _, wt := range worktrees {
		atTarget := fspath.Real(wt.Path) == target
		if !atTarget && (wt.Branch != branch || workspace.SnapshotRef(ctx, repo, branch) != "") {
			continue
		}
		if wt.Missing && wt.Locked {
			if atTarget {
				return fmt.Errorf("The worktree at %s is locked and missing. Reconnect it before activating this overlay.", wt.Path)
			}
			return fmt.Errorf("A locked worktree at %s holds this branch. Reconnect it and switch it to another branch, or choose a different branch here.", wt.Path)
		}
		if atTarget {
			if wt.Missing {
				return errors.New("The missing worktree is still registered in Git. Choose Prune stale worktrees in the branch picker before applying.")
			}
			continue
		}
		if wt.Missing {
			return errors.New("Git still reserves this branch for a missing worktree. Choose Prune stale worktrees in the branch picker before applying.")
		}
		if owner := OwnerOf(root, wt.Path); owner != "" {
			return fmt.Errorf("Overlay %s already uses this branch. Switch its worktree to another branch before applying.", owner)
		}
		if wt.Main {
			return errors.New("This branch is open in the main checkout. Switch that checkout to another branch before applying.")
		}
		return fmt.Errorf("This branch is already checked out at %s. Switch that worktree to another branch before applying.", wt.Path)
	}
	return nil
}

func Provision(root, overlayID string, repos []config.OverlayRepo) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if err := (config.Overlay{ID: overlayID, Repos: repos}).ValidatePaths(); err != nil {
			return err
		}
		// Check all branches before creating any worktree. The desktop preview
		// can be stale, and other clients can activate without a preview.
		for _, r := range repos {
			if err := CheckWorktree(ctx, root, overlayID, r.Repo, r.Branch); err != nil {
				return fmt.Errorf("%s: %w", r.Repo, err)
			}
		}
		var failures []string
		for _, r := range repos {
			if err := ctx.Err(); err != nil {
				return err
			}
			log(fmt.Sprintf("== %s on %s", r.Repo, r.Branch))
			repo := workspace.RepoPath(root, r.Repo)
			target := WorktreePath(root, overlayID, r.Repo)
			if err := provisionCheckout(ctx, repo, target, r.Branch, log); err != nil {
				failures = append(failures, r.Repo+": "+err.Error())
				log("error: " + err.Error())
			}
		}
		return failuresError("provisioned", failures)
	}
}

func provisionCheckout(ctx context.Context, repo, target, branch string, log func(string)) error {
	info, err := os.Lstat(target)
	switch {
	case err == nil:
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a worktree; move or remove it", target)
		}
		if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
			return prepareExisting(ctx, repo, target, branch, log)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s exists and is not a worktree; move or remove it", target)
		}
		log("removing empty leftover folder: " + target)
		if err := os.Remove(target); err != nil {
			return err
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	out, snapshot, err := workspace.AddWorktree(ctx, repo, target, branch)
	jobs.LogLines(out, log)
	if err != nil {
		return err
	}
	log("created " + target)
	if err := recordSnapshotSource(ctx, target, branch, snapshot); err != nil {
		return err
	}
	if err := copyIgnored(ctx, repo, target, log); err != nil {
		return fmt.Errorf("copying ignored files: %w", err)
	}
	return nil
}

func failuresError(verb string, failures []string) error {
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%s not %s: %s", plural.Count(len(failures), "repo", "repos"), verb, strings.Join(failures, "; "))
}
