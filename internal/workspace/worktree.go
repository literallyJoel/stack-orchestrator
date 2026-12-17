package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// Worktree is one entry from `git worktree list`. Branch is empty when the
// worktree is detached.
type Worktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	// Missing is true when the worktree's folder is gone. Git still counts its
	// branch as checked out until the entry is pruned.
	Missing bool `json:"missing"`
	Main    bool `json:"main"`
	// Overlay names the overlay that manages this worktree, when it is one the app made.
	Overlay string `json:"overlay,omitempty"`
}

func ListWorktrees(ctx context.Context, repoPath string) ([]Worktree, error) {
	out, err := Git(ctx, repoPath, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var result []Worktree
	var cur *Worktree
	flush := func() {
		if cur != nil {
			if _, err := os.Stat(cur.Path); err != nil {
				cur.Missing = true
			}
			result = append(result, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(out, "\x00") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			// Git lists the main checkout first.
			cur = &Worktree{Path: strings.TrimPrefix(line, "worktree "), Main: len(result) == 0}
		case cur == nil:
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case strings.HasPrefix(line, "prunable"):
			cur.Missing = true
		}
	}
	flush()
	return result, nil
}

// CurrentBranch returns the branch checked out at dir, or "" when dir is not in
// a git repository or HEAD is detached.
func CurrentBranch(ctx context.Context, dir string) string {
	out, err := Git(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(out)
	if branch == "HEAD" {
		return ""
	}
	return branch
}

// OtherWorktrees lists the worktrees of repo, excluding its own checkout.
func OtherWorktrees(ctx context.Context, repo Repo) ([]Worktree, error) {
	wts, err := ListWorktrees(ctx, repo.Path)
	if err != nil {
		return nil, err
	}
	main := fspath.Real(repo.Path)
	out := []Worktree{}
	for _, wt := range wts {
		if fspath.Real(wt.Path) != main {
			out = append(out, wt)
		}
	}
	return out, nil
}

// PruneWorktrees removes git's records of worktrees whose folders are gone, so
// their branches are free again. It leaves every existing worktree alone.
func PruneWorktrees(repoPath string) jobs.Func {
	return GitJob(repoPath, "worktree", "prune")
}

// A manually moved worktree can still appear at its old registered path.
// Its private Git directory must also point back to the checkout on disk.
func RequireLinkedWorktree(ctx context.Context, repoPath, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a worktree directory", path)
	}
	worktrees, err := ListWorktrees(ctx, repoPath)
	if err != nil {
		return err
	}
	target := fspath.Real(path)
	if target == fspath.Real(repoPath) {
		return errors.New("the repository checkout cannot be used as its own linked worktree")
	}
	for _, wt := range worktrees {
		if wt.Main || wt.Missing || fspath.Real(wt.Path) != target {
			continue
		}
		common, err := Git(ctx, path, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		canonical, err := Git(ctx, repoPath, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		commonDir := fspath.Real(strings.TrimSuffix(canonical, "\n"))
		if fspath.Real(strings.TrimSuffix(common, "\n")) != commonDir {
			break
		}
		link, err := Git(ctx, path, "rev-parse", "--path-format=absolute", "--git-path", "gitdir")
		if err != nil {
			return err
		}
		link = strings.TrimSuffix(link, "\n")
		registry := filepath.Join(commonDir, "worktrees")
		relative, inside := fspath.Relative(link, registry)
		if !inside || filepath.Base(relative) != "gitdir" {
			break
		}
		root, err := os.OpenRoot(registry)
		if err != nil {
			return fmt.Errorf("cannot open worktree registry in %s: %w", commonDir, err)
		}
		contents, err := root.ReadFile(relative)
		_ = root.Close()
		if err != nil {
			return fmt.Errorf("cannot verify the worktree registration in %s: %v", path, err)
		}
		checkout := strings.TrimSuffix(string(contents), "\n")
		if !filepath.IsAbs(checkout) {
			checkout = filepath.Join(filepath.Dir(link), checkout)
		}
		if fspath.Real(filepath.Dir(checkout)) == target && filepath.Base(checkout) == ".git" {
			return nil
		}
		break
	}
	return errors.New("the folder is no longer a linked worktree of this repository")
}

// Git reserves the path and the checked-out branch until a missing
// registration is pruned. Detached snapshots only need the path.
func WorktreeConflict(ctx context.Context, repoPath, branch, target string) error {
	worktrees, err := ListWorktrees(ctx, repoPath)
	if err != nil {
		return err
	}
	snapshot := SnapshotRef(ctx, repoPath, branch) != ""
	target = fspath.Real(target)
	for _, wt := range worktrees {
		if fspath.Real(wt.Path) == target {
			if wt.Missing {
				return fmt.Errorf("the missing worktree at %s is still registered in Git; prune it before recreating it", wt.Path)
			}
			continue
		}
		if !snapshot && wt.Branch == branch {
			return fmt.Errorf("branch %s is already checked out in %s; Git will refuse a second checkout", branch, wt.Path)
		}
	}
	return nil
}
