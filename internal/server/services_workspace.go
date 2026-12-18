package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

type WorkspaceService struct{ d *Deps }

// Update fast-forwards a repo's main checkout from its upstream, as a job. It
// is only started for a checkout that is behind and can fast-forward. With stash
// set, uncommitted changes are stashed around the update. The refusal explains
// why otherwise.
func (s *WorkspaceService) Update(repo string, stash bool) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		_, target, err := s.d.findRepo(repo)
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		if reason := workspace.FastForwardBlocker(workspace.InspectCheckout(ctx, target), stash); reason != "" {
			return overlayJob{}, fmt.Errorf("%s was not updated: %s", repo, reason)
		}
		title := "update " + repo
		if stash {
			title = "stash and update " + repo
		}
		return overlayJob{title: title, run: workspace.FastForward(target.Path, stash)}, nil
	})
}

// Checkpoint records the uncommitted work in a repo's main checkout as a stash
// and keeps the working tree as it was.
func (s *WorkspaceService) Checkpoint(repo string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		_, target, err := s.d.findRepo(repo)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: "checkpoint " + repo, run: workspace.Checkpoint(target.Path, repo)}, nil
	})
}

func otherWorktree(repo workspace.Repo, path string) (workspace.Worktree, error) {
	ctx, cancel := requestContext()
	defer cancel()
	others, err := workspace.OtherWorktrees(ctx, repo)
	if err != nil {
		return workspace.Worktree{}, err
	}
	if i := slices.IndexFunc(others, func(wt workspace.Worktree) bool { return wt.Path == path }); i >= 0 {
		return others[i], nil
	}
	return workspace.Worktree{}, fmt.Errorf("%s is not a worktree of %s", path, repo.Name)
}

// FetchAll fetches origin for every repo in the workspace, as a job. An automatic
// fetch respects the back-off after a repo's fetch fails; a manual one does not.
func (s *WorkspaceService) FetchAll(auto bool) (jobs.Info, error) {
	root, err := s.d.root()
	if err != nil {
		return jobs.Info{}, err
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return jobs.Info{}, err
	}
	title := "fetch all repos"
	if auto {
		title = "auto-fetch repos"
	}
	return s.d.Jobs.Start(title, s.d.Fetches.FetchAll(repos, auto)), nil
}

// RemoveWorktree deletes one of a repo's worktrees, as a job. Git refuses when
// the worktree has uncommitted changes. The main checkout, a worktree that is
// already missing, and the active overlay's worktrees are not touched.
func (s *WorkspaceService) RemoveWorktree(repo, path string) (jobs.Info, error) {
	return s.RemoveWorktreeWithMode(repo, path, workspace.RemoveClean, "")
}

func (s *WorkspaceService) PreviewWorktreeRemoval(repo, path string) (workspace.Removal, error) {
	_, target, err := s.removableWorktree(repo, path)
	if err != nil {
		return workspace.Removal{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return workspace.InspectRemoval(ctx, repo, target)
}

func (s *WorkspaceService) RemoveWorktreeWithMode(repo, path string, mode workspace.RemovalMode, reviewID string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		if err := mode.Validate(); err != nil {
			return overlayJob{}, err
		}
		repoPath, target, err := s.removableWorktree(repo, path)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: "remove worktree " + filepath.Base(target), run: func(ctx context.Context, log func(string)) error {
			return workspace.RemoveLinked(ctx, repoPath, target, mode, reviewID, log)
		}}, nil
	})
}

func (s *WorkspaceService) removableWorktree(repo, path string) (string, string, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return "", "", err
	}
	target, err := workspace.Find(root, repo)
	if err != nil {
		return "", "", err
	}
	wt, err := otherWorktree(target, path)
	if err != nil {
		return "", "", err
	}
	if wt.Missing {
		return "", "", fmt.Errorf("%s is already gone from disk; prune it instead", path)
	}
	if set.ActiveOverlayID != "" && overlay.OwnerOf(root, wt.Path) == set.ActiveOverlayID {
		return "", "", errors.New("that worktree belongs to the active overlay; deactivate the overlay first")
	}
	return target.Path, wt.Path, nil
}

func (s *WorkspaceService) Inventory() ([]workspace.RepoStatus, error) {
	root, err := s.d.root()
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return inventory(ctx, root)
}

func inventory(ctx context.Context, root string) ([]workspace.RepoStatus, error) {
	repos, err := workspace.Discover(root)
	if err != nil {
		return nil, err
	}
	statuses := make([]workspace.RepoStatus, len(repos))
	workspace.ReadRepos(len(repos), func(i int) {
		statuses[i] = workspace.Inspect(ctx, repos[i])
		completeRepoStatus(ctx, root, repos[i], &statuses[i])
	})
	return statuses, nil
}

func completeRepoStatus(ctx context.Context, root string, repo workspace.Repo, status *workspace.RepoStatus) {
	wts, err := workspace.OtherWorktrees(ctx, repo)
	if err != nil {
		status.Error = err.Error()
		return
	}
	tagOverlays(root, wts)
	status.Worktrees = wts
	status.Preview = workspace.PreviewCheckout(ctx, *status)
}

func (s *WorkspaceService) RepoNames() ([]string, error) {
	root, err := s.d.root()
	if err != nil {
		return nil, err
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(repos))
	for _, r := range repos {
		names = append(names, r.Name)
	}
	return names, nil
}

func (s *WorkspaceService) RepoBranches(repo string) ([]workspace.Branch, error) {
	root, target, err := s.d.findRepo(repo)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	list, err := workspace.Branches(ctx, target.Path)
	for _, b := range list {
		tagOverlays(root, b.CheckedOutIn)
	}
	return list, err
}

func tagOverlays(root string, wts []workspace.Worktree) {
	for i := range wts {
		wts[i].Overlay = overlay.OwnerOf(root, wts[i].Path)
	}
}

// PruneWorktrees removes git's records of a repo's worktrees whose folders are
// gone, as a job. Worktrees that still exist are not touched.
func (s *WorkspaceService) PruneWorktrees(repo string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		_, target, err := s.d.findRepo(repo)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: "prune worktrees of " + repo, run: workspace.PruneWorktrees(target.Path)}, nil
	})
}

// FetchRepo fetches origin for a repo, as a job, so the branch picker sees
// branches pushed since the last fetch.
func (s *WorkspaceService) FetchRepo(repo string) (jobs.Info, error) {
	_, target, err := s.d.findRepo(repo)
	if err != nil {
		return jobs.Info{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	if !workspace.HasOrigin(ctx, target.Path) {
		return jobs.Info{}, fmt.Errorf("%s has no origin remote, so there is nothing to fetch", repo)
	}
	return s.d.Jobs.Start("fetch "+repo, s.d.Fetches.FetchOrigin(target.Path)), nil
}

// Clone clones a repository into the workspace, as a job, with the git
// credentials the server has. Its folder is the repository's name.
func (s *WorkspaceService) Clone(remote string) (jobs.Info, error) {
	root, err := s.d.root()
	if err != nil {
		return jobs.Info{}, err
	}
	folder, err := workspace.CloneFolder(remote)
	if err != nil {
		return jobs.Info{}, err
	}
	run, err := workspace.Clone(root, remote, folder)
	if err != nil {
		return jobs.Info{}, err
	}
	return s.d.Jobs.Start("clone "+folder, run), nil
}

// EditorPath checks that path is a folder or file in the workspace that an
// editor can open, and returns it cleaned. The client opens it.
func (s *WorkspaceService) EditorPath(path string) (string, error) {
	root, err := s.d.root()
	if err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || !fspath.Within(path, root) {
		return "", fmt.Errorf("%s is outside the workspace", path)
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("%s does not exist", path)
	}
	return path, nil
}

func (d *Deps) findRepo(name string) (string, workspace.Repo, error) {
	root, err := d.root()
	if err != nil {
		return "", workspace.Repo{}, err
	}
	repo, err := workspace.Find(root, name)
	return root, repo, err
}
