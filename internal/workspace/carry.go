package workspace

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// CarriedChanges are a checkout's uncommitted changes, held in a stash entry
// while its branch moves to another worktree.
type CarriedChanges struct {
	stash  savedStash
	branch string
}

// CarryChanges stashes the staged, unstaged and untracked changes in path. It
// returns empty CarriedChanges when there is nothing to carry.
func CarryChanges(ctx context.Context, path, branch, message string, log func(string)) (CarriedChanges, error) {
	changes, err := readChanges(ctx, path)
	if err != nil {
		return CarriedChanges{}, err
	}
	if changes.conflicted {
		return CarriedChanges{}, fmt.Errorf("%s has unresolved merge conflicts", path)
	}
	if len(changes.modified)+len(changes.untracked) == 0 {
		return CarriedChanges{}, nil
	}
	saved, err := stashAll(ctx, path, message, log)
	if err == nil && saved == "" {
		err = errors.New("git did not record the stash")
	}
	return CarriedChanges{stash: saved, branch: branch}, err
}

// Apply restores the changes in path, keeping what was staged, then drops the
// stash entry. When they do not apply cleanly the entry is kept and named in
// the error.
func (c CarriedChanges) Apply(ctx context.Context, path string, log func(string)) error {
	if c.stash == "" {
		return nil
	}
	// Cancellation or a failed switch can leave the checkout on a different
	// branch. Never apply (and drop) the stash there.
	ctx, cancel := RecoveryContext(ctx)
	defer cancel()
	if CurrentBranch(ctx, path) != c.branch {
		return fmt.Errorf("%s is not on %s; uncommitted changes are kept in git stash %s", path, c.branch, c.stash)
	}
	if err := c.stash.restore(ctx, path, log); err != nil {
		return fmt.Errorf("the uncommitted changes did not apply in %s and are kept in git stash %s: %w", path, c.stash, err)
	}
	c.stash.release(ctx, path, log)
	return nil
}

// Clean reports an error unless path has no uncommitted changes.
func Clean(ctx context.Context, path string) error {
	changes, err := readChanges(ctx, path)
	if err != nil {
		return err
	}
	if n := len(changes.modified) + len(changes.untracked); n > 0 {
		return fmt.Errorf("%s has %d uncommitted change(s); commit them or park them in an overlay first", path, n)
	}
	return nil
}

// Switch checks out branch in the checkout at path. A branch that exists only
// on origin is created to track it.
func Switch(ctx context.Context, path, branch string, log func(string)) error {
	out, err := Git(ctx, path, "switch", branch)
	jobs.LogLines(out, log)
	return err
}

// MainBranchToMove returns the branch the main checkout at repoPath is on when
// it can move into a worktree: one that is not the default branch, which the
// main checkout switches to in its place.
func MainBranchToMove(ctx context.Context, repoPath string) (branch, defaultBranch string, err error) {
	branch = CurrentBranch(ctx, repoPath)
	if branch == "" {
		return "", "", errors.New("the main checkout is not on a branch")
	}
	defaultBranch = DefaultBranch(ctx, repoPath)
	switch {
	case defaultBranch == "":
		return "", "", errors.New("the repo has no default branch to switch the main checkout to")
	case branch == defaultBranch:
		return "", "", fmt.Errorf("the main checkout is already on %s", defaultBranch)
	}
	holders, err := checkedOutIn(ctx, repoPath)
	if err != nil {
		return "", "", err
	}
	if wts := holders[defaultBranch]; len(wts) > 0 {
		return "", "", fmt.Errorf("%s is checked out in %s", defaultBranch, wts[0].Path)
	}
	return branch, defaultBranch, nil
}

// RecoveryContext gives each checkout or stash restoration its own deadline,
// even when the job that moved the branch was cancelled.
func RecoveryContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
}
