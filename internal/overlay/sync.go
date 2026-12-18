package overlay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

type syncTarget struct{ repo, path, base string }

// A SyncPlan can only be built after checking every affected worktree.
// The caller holds the overlay lock across planning and execution.
type SyncPlan struct {
	strategy workspace.SyncStrategy
	targets  []syncTarget
}

func PlanSync(ctx context.Context, root string, o config.Overlay, strategy workspace.SyncStrategy) (SyncPlan, error) {
	id := o.ID
	hasBranch := false
	var targets []syncTarget
	var conflicts []string
	for _, r := range o.Repos {
		repoPath := workspace.RepoPath(root, r.Repo)
		if r.Branch == workspace.DefaultBranch(ctx, repoPath) {
			continue
		}
		hasBranch = true
		base := workspace.BaseRef(ctx, repoPath)
		if base == "" {
			return SyncPlan{}, fmt.Errorf("%s has no default branch to bring %s up to date with", r.Repo, r.Branch)
		}
		path := WorktreePath(root, id, r.Repo)
		if err := workspace.RequireLinkedWorktree(ctx, repoPath, path); errors.Is(err, os.ErrNotExist) {
			return SyncPlan{}, fmt.Errorf("the %s worktree of %s does not exist yet; activate the overlay to create it", r.Repo, id)
		} else if err != nil {
			return SyncPlan{}, err
		}
		st := workspace.InspectCheckout(ctx, workspace.Repo{Name: r.Repo, Path: path})
		switch {
		case st.Error != "":
			return SyncPlan{}, fmt.Errorf("%s: %s", r.Repo, st.Error)
		case st.Branch != r.Branch:
			return SyncPlan{}, fmt.Errorf("the %s worktree is not on %s", r.Repo, r.Branch)
		}
		// Rebasing even an up-to-date branch can flatten its merges and
		// reopen conflicts that have already been resolved.
		missing, err := workspace.Git(ctx, path, "rev-list", "-1", "--end-of-options", "HEAD.."+base)
		if err != nil {
			return SyncPlan{}, fmt.Errorf("%s: %w", r.Repo, err)
		}
		if missing == "" {
			continue
		}
		if st.Changed > 0 {
			return SyncPlan{}, fmt.Errorf("the %s worktree has uncommitted changes; commit or stash them first", r.Repo)
		}
		files, err := workspace.MergeConflicts(ctx, repoPath, base, "refs/heads/"+r.Branch)
		if err != nil {
			return SyncPlan{}, err
		}
		if len(files) > 0 {
			conflicts = append(conflicts, fmt.Sprintf("%s (%s)", r.Repo, strings.Join(files, ", ")))
		}
		targets = append(targets, syncTarget{r.Repo, path, base})
	}
	if len(conflicts) > 0 {
		return SyncPlan{}, fmt.Errorf("nothing was changed, because these would conflict with their base: %s", strings.Join(conflicts, "; "))
	}
	if !hasBranch {
		return SyncPlan{}, fmt.Errorf("%s has no branches to bring up to date", id)
	}

	return SyncPlan{strategy, targets}, nil
}

func (plan SyncPlan) Run(ctx context.Context, log func(string)) error {
	if len(plan.targets) == 0 {
		log("All branches are up to date.")
		return nil
	}
	for _, tg := range plan.targets {
		log("== " + tg.repo + ": " + string(plan.strategy) + " onto " + strings.TrimPrefix(tg.base, "refs/remotes/"))
		if err := workspace.Sync(ctx, tg.path, tg.base, plan.strategy, log); err != nil {
			return fmt.Errorf("%s: %w", tg.repo, err)
		}
	}
	return nil
}
