package server

import (
	"context"
	"slices"
	"sort"

	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

func (t *coreTools) workspaceDescribe(ctx context.Context, _ map[string]any) (any, error) {
	root, set, err := t.d.settings()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	repos, err := inventory(ctx, root)
	if err != nil {
		return nil, err
	}
	stacks := make([]map[string]any, 0, len(set.Stacks))
	for _, st := range set.Stacks {
		entry := map[string]any{"id": st.ID, "name": st.Name, "active": st.ID == set.ActiveStackID, "composeFiles": st.ComposeFiles, "profiles": st.Profiles}
		r, err := stackRuntime(root, set, st)
		var svcs []ServiceView
		if err == nil {
			svcs, err = r.services(ctx)
		}
		if err != nil {
			entry["error"] = err.Error()
		} else {
			entry["services"] = svcs
		}
		stacks = append(stacks, entry)
	}
	overlays, err := overlayViews(ctx, root, set)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"workspaceRoot":  root,
		"worktreeFolder": overlay.WorktreeDirName,
		"repos":          repos,
		"stacks":         stacks,
		"activeStack":    set.ActiveStackID,
		"activeOverlay":  set.ActiveOverlayID,
		"overlays":       overlays,
	}, nil
}

func (t *coreTools) repoDependencies(ctx context.Context, args map[string]any) (any, error) {
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	r, err := t.selectedRuntime(args)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	svcs, err := r.services(ctx)
	if err != nil {
		return nil, err
	}
	var own []string
	related := map[string]bool{}
	for _, s := range svcs {
		if !slices.Contains(s.Repos, repo) {
			continue
		}
		own = append(own, s.Name)
		for _, r := range s.Repos {
			if r != repo {
				related[r] = true
			}
		}
	}
	others := make([]string, 0, len(related))
	for r := range related {
		others = append(others, r)
	}
	sort.Strings(others)
	return map[string]any{
		"repo":         repo,
		"services":     own,
		"relatedRepos": others,
		"basis":        "Services that build from or mount the repo, in the compose files. The related repos are the other repos those services use. Check these with the user when unsure.",
	}, nil
}

func (t *coreTools) repoStatus(ctx context.Context, args map[string]any) (any, error) {
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	root, target, err := t.d.findRepo(repo)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	status := workspace.Inspect(ctx, target)
	completeRepoStatus(ctx, root, target, &status)
	return status, nil
}

func (t *coreTools) repoCreateBranch(ctx context.Context, args map[string]any) (any, error) {
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	branch, err := requireArg(args, "branch")
	if err != nil {
		return nil, err
	}
	_, target, err := t.d.findRepo(repo)
	if err != nil {
		return nil, err
	}
	if err := workspace.CreateBranch(ctx, target.Path, branch, argString(args, "base")); err != nil {
		return nil, err
	}
	return map[string]any{"repo": repo, "branch": branch, "created": true}, nil
}

func (t *coreTools) repoUpdate(_ context.Context, args map[string]any) (any, error) {
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	return t.jobResult((&WorkspaceService{d: t.d}).Update(repo, argBool(args, "stash")))
}
