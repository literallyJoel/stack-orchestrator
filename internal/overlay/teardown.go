package overlay

import (
	"context"
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// PreviewTeardown finds the worktrees still on disk and inspects their files.
func PreviewTeardown(ctx context.Context, root, overlayID string, repos []string) ([]workspace.Removal, error) {
	if err := fspath.ValidateComponent(overlayID); err != nil {
		return nil, err
	}
	out := make([]workspace.Removal, 0, len(repos))
	for _, name := range repos {
		if err := fspath.ValidateComponent(name); err != nil {
			return nil, err
		}
		target := WorktreePath(root, overlayID, name)
		repo := workspace.RepoPath(root, name)
		exists, err := linkedWorktreeExists(ctx, repo, target)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if !exists {
			continue
		}
		preview, err := workspace.InspectRemoval(ctx, name, target)
		if err != nil {
			return nil, err
		}
		out = append(out, preview)
	}
	return out, nil
}

func Teardown(root, overlayID string, repos []string, mode workspace.RemovalMode, reviewIDs map[string]string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if err := mode.Validate(); err != nil {
			return err
		}
		previews, err := PreviewTeardown(ctx, root, overlayID, repos)
		if err != nil {
			return err
		}
		for _, preview := range previews {
			if err := preview.Validate(mode, reviewIDs[preview.Path]); err != nil {
				return fmt.Errorf("%s: %w", preview.Repo, err)
			}
		}
		var failures []string
		for _, preview := range previews {
			if err := ctx.Err(); err != nil {
				return err
			}
			log("== " + preview.Repo)
			repo := workspace.RepoPath(root, preview.Repo)
			if err := workspace.RemoveLinked(ctx, repo, preview.Path, mode, reviewIDs[preview.Path], log); err != nil {
				failures = append(failures, preview.Repo+": "+err.Error())
				log("error: " + err.Error())
				continue
			}
			log("removed " + preview.Path)
		}
		return errors.Join(failuresError("removed", failures), removeRecordIfEmpty(root, overlayID))
	}
}
