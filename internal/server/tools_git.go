package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/plural"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/literallyJoel/stack-orchestrator/pkg/naming"
)

// The Git methods the git plugin builds on (core-api.md, "Tools"), so that
// workspace repos have one Git layer. Those that change local branches, stashes
// or checkouts hold the overlay lock, as overlay and worktree changes do.

func (t *coreTools) repoArg(args map[string]any) (string, workspace.Repo, error) {
	name, err := requireArg(args, "repo")
	if err != nil {
		return "", workspace.Repo{}, err
	}
	return t.d.findRepo(name)
}

// baseArg is the base argument, or the repo's default branch without one.
func baseArg(ctx context.Context, repo workspace.Repo, args map[string]any) (string, error) {
	if base := argString(args, "base"); base != "" {
		return base, nil
	}
	if base := workspace.BaseRef(ctx, repo.Path); base != "" {
		return base, nil
	}
	return "", fmt.Errorf("%s has no default branch; give a base", repo.Name)
}

// overviewTTL is how long repos.overview keeps its answer, so a board and its
// badges loading together run git once.
const overviewTTL = 5 * time.Second

type overviewCache struct {
	mu   sync.Mutex
	root string
	at   time.Time
	val  []workspace.RepoOverview
}

// repoOverview reads every repo and worktree in the workspace. A job that ends
// may have changed them, so the cached answer is not used after one has.
func (t *coreTools) repoOverview(ctx context.Context, _ map[string]any) (any, error) {
	root, err := t.d.root()
	if err != nil {
		return nil, err
	}
	c := &t.d.overviews
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.root == root && time.Since(c.at) < overviewTTL && !t.jobEndedSince(c.at) {
		return c.val, nil
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	at := time.Now()
	val := workspace.OverviewAll(ctx, repos)
	for i := range val {
		for j := range val[i].Checkouts {
			if co := &val[i].Checkouts[j]; !co.Main {
				co.Overlay = overlay.OwnerOf(root, co.Path)
			}
		}
	}
	c.root, c.at, c.val = root, at, val
	return val, nil
}

func (t *coreTools) jobEndedSince(at time.Time) bool {
	for _, j := range t.d.Jobs.List() {
		if j.EndedAt.After(at) {
			return true
		}
	}
	return false
}

func (t *coreTools) repoCompare(ctx context.Context, args map[string]any) (any, error) {
	return t.betweenRefs(ctx, args, func(ctx context.Context, repo workspace.Repo, base, head string) (any, error) {
		return workspace.Compare(ctx, repo.Path, base, head)
	})
}

func (t *coreTools) repoCheckMerge(ctx context.Context, args map[string]any) (any, error) {
	return t.betweenRefs(ctx, args, func(ctx context.Context, repo workspace.Repo, base, head string) (any, error) {
		conflicts, err := workspace.MergeConflicts(ctx, repo.Path, base, head)
		if err != nil {
			return nil, err
		}
		return map[string]any{"repo": repo.Name, "base": base, "head": head, "clean": len(conflicts) == 0, "conflicts": conflicts}, nil
	})
}

// betweenRefs runs read for the repo, head and base arguments.
func (t *coreTools) betweenRefs(ctx context.Context, args map[string]any, read func(context.Context, workspace.Repo, string, string) (any, error)) (any, error) {
	_, repo, err := t.repoArg(args)
	if err != nil {
		return nil, err
	}
	head, err := requireArg(args, "head")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	base, err := baseArg(ctx, repo, args)
	if err != nil {
		return nil, err
	}
	return read(ctx, repo, base, head)
}

func (t *coreTools) repoStashes(ctx context.Context, args map[string]any) (any, error) {
	_, repo, err := t.repoArg(args)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return workspace.Stashes(ctx, repo.Path)
}

func (t *coreTools) repoCommitPushed(ctx context.Context, args map[string]any) (any, error) {
	_, repo, err := t.repoArg(args)
	if err != nil {
		return nil, err
	}
	commit, err := requireArg(args, "commit")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	pushed, err := workspace.CommitPushed(ctx, repo.Path, commit)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo.Name, err)
	}
	return map[string]any{"repo": repo.Name, "commit": commit, "pushed": pushed}, nil
}

// unpushedRepo is one repo of overlays.unpushed.
type unpushedRepo struct {
	Repo string `json:"repo"`
	workspace.PushStatus
}

// overlayUnpushed counts the commits in each of an overlay's worktrees that
// are on no branch of origin. Repos without a worktree have none to lose.
func (t *coreTools) overlayUnpushed(ctx context.Context, args map[string]any) (any, error) {
	id, err := requireArg(args, "id")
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
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	repos := []unpushedRepo{}
	for _, r := range o.Repos {
		path := overlay.WorktreePath(root, id, r.Repo)
		if err := workspace.RequireLinkedWorktree(ctx, workspace.RepoPath(root, r.Repo), path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Repo, err)
		}
		status, err := workspace.InspectPush(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Repo, err)
		}
		repos = append(repos, unpushedRepo{r.Repo, status})
	}
	return map[string]any{"overlay": id, "repos": repos}, nil
}

func (t *coreTools) repoCreateBranch(_ context.Context, args map[string]any) (any, error) {
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		branch, err := requireArg(args, "branch")
		if err != nil {
			return overlayJob{}, err
		}
		names, err := argList[string](args, "repos", "repo names")
		if err != nil {
			return overlayJob{}, err
		}
		root, err := t.d.root()
		if err != nil {
			return overlayJob{}, err
		}
		starts := make([]workspace.BranchStart, len(names))
		for i, name := range names {
			if starts[i].Repo, err = workspace.Find(root, name); err != nil {
				return overlayJob{}, err
			}
			starts[i].Base = argString(args, "base")
		}
		ctx, cancel := requestContext()
		defer cancel()
		set, err := workspace.PlanBranchSet(ctx, branch, starts)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: "create branch " + branch + " in " + plural.Count(len(names), "repo", "repos"), run: set.Create}, nil
	}))
}

func (t *coreTools) repoFetchAll(context.Context, map[string]any) (any, error) {
	return t.jobResult((&WorkspaceService{d: t.d}).FetchAll(false))
}

func (t *coreTools) repoFetchPullRequest(_ context.Context, args map[string]any) (any, error) {
	_, repo, err := t.repoArg(args)
	if err != nil {
		return nil, err
	}
	number, ok := args["number"].(float64)
	if !ok || number < 1 || number != float64(int(number)) {
		return nil, errors.New("number must be a pull request number")
	}
	n := int(number)
	title := fmt.Sprintf("fetch pull request #%d of %s into %s", n, repo.Name, naming.PullRequestBranch(n))
	return t.jobResult(t.d.Jobs.Start(title, workspace.FetchPullRequest(repo.Path, n)), nil)
}

func (t *coreTools) repoPush(_ context.Context, args map[string]any) (any, error) {
	_, repo, err := t.repoArg(args)
	if err != nil {
		return nil, err
	}
	branch, err := requireArg(args, "branch")
	if err != nil {
		return nil, err
	}
	lease := argBool(args, "forceWithLease")
	title := "push " + branch + " of " + repo.Name
	if lease {
		title = "force-push " + branch + " of " + repo.Name + " with lease"
	}
	return t.jobResult(t.d.Jobs.Start(title, workspace.Push(repo.Path, branch, argString(args, "expectedTip"), lease)), nil)
}

// repoUpdateAll fast-forwards every main checkout that can be, the way
// repos.update does one, and says why it left out the others.
func (t *coreTools) repoUpdateAll(context.Context, map[string]any) (any, error) {
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		root, err := t.d.root()
		if err != nil {
			return overlayJob{}, err
		}
		repos, err := workspace.Discover(root)
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		var ready []workspace.Repo
		var skipped []string
		for i, st := range workspace.InspectAll(ctx, repos) {
			if reason := workspace.FastForwardBlocker(st, false); reason != "" {
				skipped = append(skipped, repos[i].Name+": "+reason)
			} else {
				ready = append(ready, repos[i])
			}
		}
		if len(ready) == 0 {
			return overlayJob{}, errors.New("no repo can be fast-forwarded")
		}
		return overlayJob{title: "fast-forward " + plural.Count(len(ready), "repo", "repos"), run: func(ctx context.Context, log func(string)) error {
			for _, s := range skipped {
				log("skipped " + s)
			}
			var failed []error
			for _, r := range ready {
				log("== " + r.Name)
				if err := workspace.FastForward(r.Path, false)(ctx, log); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", r.Name, err))
				}
			}
			return errors.Join(failed...)
		}}, nil
	}))
}

func (t *coreTools) repoDeleteBranches(_ context.Context, args map[string]any) (any, error) {
	type deletion struct {
		Repo            string `json:"repo"`
		Branch          string `json:"branch"`
		ExpectedTip     string `json:"expectedTip"`
		DiscardUnpushed bool   `json:"discardUnpushed"`
		plan            workspace.BranchDeletion
	}
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		list, err := argList[deletion](args, "branches", "{repo, branch, expectedTip?, discardUnpushed?}")
		if err != nil {
			return overlayJob{}, err
		}
		if len(list) == 0 {
			return overlayJob{}, errors.New("choose at least one branch")
		}
		root, err := t.d.root()
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()

		var refused []error
		for i, d := range list {
			repo, err := workspace.Find(root, d.Repo)
			if err == nil {
				list[i].plan, err = workspace.PlanBranchDeletion(ctx, repo.Path, d.Branch, d.ExpectedTip, d.DiscardUnpushed)
			}
			if err != nil {
				refused = append(refused, fmt.Errorf("%s: %w", d.Repo, err))
			}
		}
		if len(refused) > 0 {
			return overlayJob{}, fmt.Errorf("nothing was deleted: %w", errors.Join(refused...))
		}
		return overlayJob{title: "delete " + plural.Count(len(list), "branch", "branches"), run: func(ctx context.Context, log func(string)) error {
			var failed []error
			for _, d := range list {
				if err := d.plan.Delete(ctx); err != nil {
					failed = append(failed, fmt.Errorf("%s %s: %w", d.Repo, d.Branch, err))
					continue
				}
				log("deleted " + d.Branch + " in " + d.Repo)
			}
			return errors.Join(failed...)
		}}, nil
	}))
}

func (t *coreTools) repoDropStashes(_ context.Context, args map[string]any) (any, error) {
	type stash struct {
		Repo string `json:"repo"`
		Hash string `json:"hash"`
		path string
	}
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		list, err := argList[stash](args, "stashes", "{repo, hash}")
		if err != nil {
			return overlayJob{}, err
		}
		if len(list) == 0 {
			return overlayJob{}, errors.New("choose at least one stash")
		}
		root, err := t.d.root()
		if err != nil {
			return overlayJob{}, err
		}

		for i, s := range list {
			repo, err := workspace.Find(root, s.Repo)
			if err != nil {
				return overlayJob{}, err
			}
			list[i].path = repo.Path
		}
		return overlayJob{title: "drop " + plural.Count(len(list), "stash", "stashes"), run: func(ctx context.Context, log func(string)) error {
			var failed []error
			for _, s := range list {
				if err := workspace.DropStash(ctx, s.path, s.Hash); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", s.Repo, err))
					continue
				}
				log(fmt.Sprintf("dropped stash %.12s in %s", s.Hash, s.Repo))
			}
			return errors.Join(failed...)
		}}, nil
	}))
}

func (t *coreTools) repoPruneWorktrees(_ context.Context, args map[string]any) (any, error) {
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		names, err := argList[string](args, "repos", "repo names")
		if err != nil {
			return overlayJob{}, err
		}
		if len(names) == 0 {
			return overlayJob{}, errors.New("choose at least one repo")
		}
		root, err := t.d.root()
		if err != nil {
			return overlayJob{}, err
		}
		paths := make([]string, len(names))
		for i, name := range names {
			repo, err := workspace.Find(root, name)
			if err != nil {
				return overlayJob{}, err
			}
			paths[i] = repo.Path
		}
		return overlayJob{title: "prune worktrees of " + plural.Count(len(names), "repo", "repos"), run: func(ctx context.Context, log func(string)) error {
			for _, path := range paths {
				if err := workspace.PruneWorktrees(path)(ctx, log); err != nil {
					return err
				}
			}
			return nil
		}}, nil
	}))
}

// overlaySync rebases or merges each of an overlay's branches onto its repo's
// default branch, in the overlay's worktrees. It first checks every repo with
// merge-tree, and changes nothing if any would conflict. Repos on the default
// branch itself are left alone.
func (t *coreTools) overlaySync(_ context.Context, args map[string]any) (any, error) {
	return t.jobResult(t.d.startOverlayJob(func() (overlayJob, error) {
		id, err := requireArg(args, "id")
		if err != nil {
			return overlayJob{}, err
		}
		strategy := workspace.SyncStrategy(argString(args, "strategy"))
		switch strategy {
		case "":
			strategy = workspace.Rebase
		case workspace.Rebase, workspace.Merge:
		default:
			return overlayJob{}, errors.New("strategy must be rebase or merge")
		}
		root, set, err := t.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		o, err := set.FindOverlay(id)
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		plan, err := overlay.PlanSync(ctx, root, o, strategy)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: fmt.Sprintf("%s %s onto its base", strategy, id), run: plan.Run}, nil
	}))
}
