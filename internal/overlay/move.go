package overlay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// CheckPark reports why the listed repos' main checkouts cannot move into a
// new overlay with the given ID, and returns the branch each would move.
func CheckPark(ctx context.Context, root, id string, repos []string) ([]config.OverlayRepo, error) {
	if err := fspath.ValidateComponent(id); err != nil {
		return nil, err
	}
	if len(repos) == 0 {
		return nil, errors.New("choose at least one repo to park")
	}
	seen := make(map[string]bool)
	var parked []config.OverlayRepo
	var problems []error
	for _, repo := range repos {
		if err := fspath.ValidateComponent(repo); err != nil {
			return nil, err
		}
		if seen[repo] {
			return nil, fmt.Errorf("repo %s was selected more than once", repo)
		}
		seen[repo] = true
		if _, err := workspace.Find(root, repo); err != nil {
			problems = append(problems, err)
			continue
		}
		branch, _, err := workspace.MainBranchToMove(ctx, workspace.RepoPath(root, repo))
		if err == nil {
			_, err = os.Lstat(WorktreePath(root, id, repo))
			if err == nil {
				err = errors.New("its worktree folder for this overlay already exists")
			} else if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", repo, err))
			continue
		}
		parked = append(parked, config.OverlayRepo{Repo: repo, Branch: branch})
	}
	return parked, errors.Join(problems...)
}

// Park moves the branch each repo's main checkout is on, with its uncommitted
// changes, into a worktree for a new overlay, and switches the main checkout
// to its default branch. The overlay is saved with the repos that moved.
func Park(root, id string, repos []config.OverlayRepo) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		var moved []config.OverlayRepo
		var failures []string
		for _, r := range repos {
			log(fmt.Sprintf("== park %s from %s", r.Branch, r.Repo))
			ok, err := parkRepo(ctx, root, id, r, log)
			if ok {
				moved = append(moved, r)
			}
			if err != nil {
				failures = append(failures, r.Repo+": "+err.Error())
				log("error: " + err.Error())
			}
		}
		if len(moved) > 0 {
			if err := Define(root, id, func(o *config.Overlay, exists bool) error {
				if exists {
					return fmt.Errorf("overlay %s was created while parking; its worktrees are in %s", id, Dir(root, id))
				}
				o.Repos = moved
				return nil
			}); err != nil {
				return err
			}
			log("saved overlay " + id)
		}
		return failuresError("parked", failures)
	}
}

// parkRepo reports whether the branch moved. It can move and still return an
// error when the carried changes did not apply.
func parkRepo(ctx context.Context, root, id string, r config.OverlayRepo, log func(string)) (bool, error) {
	main := workspace.RepoPath(root, r.Repo)
	branch, defaultBranch, err := workspace.MainBranchToMove(ctx, main)
	if err != nil {
		return false, err
	}
	if branch != r.Branch {
		return false, fmt.Errorf("the main checkout moved to %s; review the change again", branch)
	}
	carried, err := workspace.CarryChanges(ctx, main, branch, "stack-orchestrator: park "+branch, log)
	if err != nil {
		return false, err
	}
	if err := workspace.Switch(ctx, main, defaultBranch, log); err != nil {
		return false, errors.Join(err, carried.Apply(ctx, main, log))
	}
	if err := provisionCheckout(ctx, main, WorktreePath(root, id, r.Repo), branch, log); err != nil {
		recovery, cancel := workspace.RecoveryContext(ctx)
		defer cancel()
		back := workspace.Switch(recovery, main, branch, log)
		return false, errors.Join(err, back, carried.Apply(recovery, main, log))
	}
	return true, carried.Apply(ctx, WorktreePath(root, id, r.Repo), log)
}

// CheckBringIntoMain reports why the overlay's branches cannot move into their
// main checkouts.
func CheckBringIntoMain(ctx context.Context, root string, o config.Overlay) error {
	if err := o.ValidatePaths(); err != nil {
		return err
	}
	var problems []error
	for _, r := range o.Repos {
		if _, err := worktreeBranch(ctx, root, o.ID, r.Repo); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", r.Repo, err))
		} else if err := workspace.Clean(ctx, workspace.RepoPath(root, r.Repo)); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", r.Repo, err))
		}
	}
	return errors.Join(problems...)
}

func worktreeBranch(ctx context.Context, root, id, repo string) (string, error) {
	target := WorktreePath(root, id, repo)
	if err := workspace.RequireLinkedWorktree(ctx, workspace.RepoPath(root, repo), target); errors.Is(err, os.ErrNotExist) {
		return "", errors.New("its worktree has not been created")
	} else if err != nil {
		return "", err
	}
	branch := workspace.CurrentBranch(ctx, target)
	if branch == "" {
		return "", errors.New("its worktree is a detached snapshot, not a branch")
	}
	return branch, nil
}

// BringIntoMain checks out each of the overlay's branches in its repo's main
// checkout, carrying the worktree's uncommitted changes, and removes the
// worktree. When the overlay is running, the stack then runs from the main
// checkouts. The overlay keeps the repos that could not move and is deleted
// when none remain.
func BringIntoMain(root string, stack config.Stack, o config.Overlay, running bool) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if err := o.ValidatePaths(); err != nil {
			return err
		}
		var moved, failures []string
		for _, r := range o.Repos {
			log("== bring " + r.Repo + " into its main checkout")
			ok, err := bringRepo(ctx, root, o.ID, r.Repo, log)
			if ok {
				moved = append(moved, r.Repo)
			}
			if err != nil {
				failures = append(failures, r.Repo+": "+err.Error())
				log("error: " + err.Error())
			}
		}
		if running && len(moved) > 0 {
			log("== run the stack from the main checkouts")
			if err := Deactivate(root, stack, o, gates.None)(ctx, log); err != nil {
				failures = append(failures, "switching to the main checkouts: "+err.Error())
			}
		}
		if err := forgetRepos(root, o.ID, moved); err != nil {
			failures = append(failures, err.Error())
		}
		return failuresError("brought into main", failures)
	}
}

func bringRepo(ctx context.Context, root, id, repo string, log func(string)) (bool, error) {
	main, target := workspace.RepoPath(root, repo), WorktreePath(root, id, repo)
	branch, err := worktreeBranch(ctx, root, id, repo)
	if err != nil {
		return false, err
	}
	if err := workspace.Clean(ctx, main); err != nil {
		return false, err
	}
	carried, err := workspace.CarryChanges(ctx, target, branch, "stack-orchestrator: bring "+branch+" into main", log)
	if err != nil {
		return false, err
	}
	out, err := workspace.Git(ctx, main, "worktree", "remove", "--", target)
	jobs.LogLines(out, log)
	if err != nil {
		return false, errors.Join(err, carried.Apply(ctx, target, log))
	}
	if err := workspace.Switch(ctx, main, branch, log); err != nil {
		recovery, cancel := workspace.RecoveryContext(ctx)
		defer cancel()
		back := provisionCheckout(recovery, main, target, branch, log)
		return false, errors.Join(err, back, carried.Apply(recovery, target, log))
	}
	return true, carried.Apply(ctx, main, log)
}

// forgetRepos drops moved repos from the overlay and deletes it once it has
// none left.
func forgetRepos(root, id string, moved []string) error {
	if len(moved) == 0 {
		return nil
	}
	remove := false
	err := Define(root, id, func(o *config.Overlay, exists bool) error {
		if !exists {
			return fmt.Errorf("overlay %s was deleted while its branches moved", id)
		}
		o.Repos = slices.DeleteFunc(o.Repos, func(r config.OverlayRepo) bool { return slices.Contains(moved, r.Repo) })
		remove = len(o.Repos) == 0
		return nil
	})
	if err != nil || !remove {
		return err
	}
	if err := config.UpdateSettings(root, func(set *config.Settings) error {
		if set.ActiveOverlayID == id {
			return fmt.Errorf("overlay %s is still running, so it was kept", id)
		}
		set.RemoveOverlay(id)
		return nil
	}); err != nil {
		return err
	}
	return removeRecordIfEmpty(root, id)
}
