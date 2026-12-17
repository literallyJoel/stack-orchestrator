package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

func (t *coreTools) overlayExamples(_ context.Context, _ map[string]any) (any, error) {
	_, set, err := t.d.settings()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(set.Overlays))
	for _, o := range set.Overlays {
		keys := make([]string, 0, len(o.Env))
		for k := range o.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out = append(out, map[string]any{"id": o.ID, "repos": o.Repos, "envNames": keys})
	}
	return out, nil
}

func (t *coreTools) overlayChanges(ctx context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	root, set, err := t.d.settings()
	if err != nil {
		return nil, err
	}
	o, err := set.FindOverlay(id)
	if err != nil {
		return nil, err
	}
	if !o.HasRepo(repo) {
		return nil, fmt.Errorf("overlay %s has no repo called %s", id, repo)
	}
	path := overlay.WorktreePath(root, id, repo)
	if err := workspace.RequireLinkedWorktree(ctx, workspace.RepoPath(root, repo), path); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the %s worktree in %s is missing", repo, id)
	} else if err != nil {
		return nil, err
	}
	status, err := workspace.Git(ctx, path, "status", "--short")
	if err != nil {
		return nil, err
	}
	stat, err := workspace.Git(ctx, path, "diff", "--stat", "HEAD")
	if err != nil {
		return nil, err
	}
	return map[string]any{"overlay": id, "repo": repo, "path": path, "status": status, "diffStat": stat}, nil
}

func (t *coreTools) overlayCreate(ctx context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	repos, env, err := overlayArgs(args)
	if err != nil {
		return nil, err
	}
	name := argString(args, "name")
	if name == "" {
		name = id
	}
	id, err = (&OverlayService{d: t.d}).save(id, name, repos, env, argBool(args, "update"), identity.CallerFrom(ctx))
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "repos": len(repos), "activated": false}, nil
}

// overlayArgs reads the repos, with their steps, and the env of an overlay
// from a tool's arguments.
func overlayArgs(args map[string]any) ([]config.OverlayRepo, map[string]string, error) {
	var repos []config.OverlayRepo
	raw, _ := json.Marshal(args["repos"])
	if err := json.Unmarshal(raw, &repos); err != nil {
		return nil, nil, fmt.Errorf("repos must be a list of {repo, branch, pre, post}: %w", err)
	}
	env := map[string]string{}
	if e, ok := args["env"].(map[string]any); ok {
		for k, v := range e {
			s, ok := v.(string)
			if !ok {
				return nil, nil, fmt.Errorf("env %s must be a string", k)
			}
			env[k] = s
		}
	}
	return repos, env, nil
}

func (t *coreTools) overlaySetBranch(_ context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	repo, err := requireArg(args, "repo")
	if err != nil {
		return nil, err
	}
	branch, err := requireArg(args, "branch")
	if err != nil {
		return nil, err
	}
	return t.jobResult((&OverlayService{d: t.d}).SetBranch(id, repo, branch))
}

func (t *coreTools) overlayActivate(_ context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
	if err != nil {
		return nil, err
	}
	return t.jobResult((&OverlayService{d: t.d}).switchOverlay(overlaySwitch{to: id, agent: true}))
}

func (t *coreTools) overlayDeactivate(_ context.Context, _ map[string]any) (any, error) {
	return t.jobResult((&OverlayService{d: t.d}).switchOverlay(overlaySwitch{agent: true}))
}

func (t *coreTools) overlayRestore(_ context.Context, _ map[string]any) (any, error) {
	return t.jobResult((&OverlayService{d: t.d}).switchOverlay(overlaySwitch{agent: true, restore: true}))
}
