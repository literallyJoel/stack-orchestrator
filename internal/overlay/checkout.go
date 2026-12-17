package overlay

import (
	"context"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

func prepareExisting(ctx context.Context, repo, target, branch string, log func(string)) error {
	if err := workspace.RequireLinkedWorktree(ctx, repo, target); err != nil {
		return err
	}
	current := workspace.CurrentBranch(ctx, target)
	ref := workspace.SnapshotRef(ctx, repo, branch)
	if current == branch {
		return nil
	}
	if current == "" && ref != "" {
		source := snapshotBranch(ctx, target)
		if source == branch {
			return nil
		}
		// Older detached checkouts can be adopted if they are already on
		// the requested branch's history.
		if source == "" {
			if _, err := workspace.Git(ctx, target, "merge-base", "--is-ancestor", "HEAD", ref); err == nil {
				return recordSnapshotSource(ctx, target, branch, true)
			}
		}
	}
	// Activation can follow a saved branch edit or a manual checkout.
	// Don't carry uncommitted work onto a different branch implicitly.
	if err := workspace.Clean(ctx, target); err != nil {
		return fmt.Errorf("cannot switch to %s: %w", branch, err)
	}
	return switchBranch(ctx, target, branch, ref, log)
}

func SetBranch(root, overlayID, repo, branch string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if err := fspath.ValidateComponent(overlayID); err != nil {
			return err
		}
		if err := fspath.ValidateComponent(repo); err != nil {
			return err
		}
		target := WorktreePath(root, overlayID, repo)
		canonical := workspace.RepoPath(root, repo)
		if err := workspace.RequireLinkedWorktree(ctx, canonical, target); err != nil {
			return err
		}
		return switchBranch(ctx, target, branch, workspace.SnapshotRef(ctx, canonical, branch), log)
	}
}

func switchBranch(ctx context.Context, target, branch, snapshotRef string, log func(string)) error {
	if err := workspace.ProtectDetached(ctx, target); err != nil {
		return err
	}
	args := []string{"switch", branch}
	if snapshotRef != "" {
		args = []string{"switch", "--detach", snapshotRef}
	} else if workspace.BranchSource(ctx, target, branch) == "" {
		args = []string{"switch", "-c", branch}
	}
	log(fmt.Sprintf("== switch %s to %s", target, branch))
	out, err := workspace.Git(ctx, target, args...)
	jobs.LogLines(out, log)
	if err != nil {
		return err
	}
	return recordSnapshotSource(ctx, target, branch, snapshotRef != "")
}

// refs/worktree is private to each Git worktree.
const snapshotSource = "refs/worktree/stack-orchestrator/snapshot"

func checkoutBranch(ctx context.Context, target string) string {
	if branch := workspace.CurrentBranch(ctx, target); branch != "" {
		return branch
	}
	return snapshotBranch(ctx, target)
}

func snapshotBranch(ctx context.Context, target string) string {
	source, _ := workspace.Git(ctx, target, "symbolic-ref", "--quiet", "--no-recurse", snapshotSource)
	return strings.TrimPrefix(strings.TrimSpace(source), "refs/heads/")
}

func recordSnapshotSource(ctx context.Context, target, branch string, snapshot bool) error {
	if snapshot {
		_, err := workspace.Git(ctx, target, "symbolic-ref", snapshotSource, "refs/heads/"+branch)
		return err
	}
	if _, err := workspace.Git(ctx, target, "symbolic-ref", "--quiet", snapshotSource); err == nil {
		_, err = workspace.Git(ctx, target, "symbolic-ref", "--delete", snapshotSource)
		return err
	}
	return nil
}
