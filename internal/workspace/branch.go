package workspace

import (
	"bufio"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CreateBranch makes a new branch in repoPath at base. It does not check the
// branch out, so the user's checkout is untouched.
func CreateBranch(ctx context.Context, repoPath, name, base string) error {
	name = strings.TrimSpace(name)
	base = strings.TrimSpace(base)
	if err := ValidBranchName(ctx, name); err != nil {
		return err
	}
	if base == "" {
		base = "HEAD"
	}
	if _, err := Git(ctx, repoPath, "branch", name, base); err != nil {
		return fmt.Errorf("could not create %s from %s: %w", name, base, err)
	}
	return nil
}

// ValidBranchName checks a branch name with git's own rules.
func ValidBranchName(ctx context.Context, name string) error {
	if name == "" {
		return fmt.Errorf("a branch needs a name")
	}
	if _, err := Git(ctx, ".", "check-ref-format", "--branch", name); err != nil {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	return nil
}

type Branch struct {
	Name string `json:"name"`
	// Snapshot is true when an overlay can use the branch without claiming it.
	Snapshot bool `json:"snapshot,omitempty"`
	// Remote is true when the branch exists only on origin.
	Remote bool `json:"remote"`
	// Updated is the time of the branch's latest commit, in Unix seconds.
	Updated int64 `json:"updated"`
	// CheckedOutIn lists the worktrees the branch is checked out in. A missing
	// one still holds the branch until it is pruned.
	CheckedOutIn []Worktree `json:"checkedOutIn"`
}

// Branches returns a repo's branches, most recently updated first. A branch that
// exists both locally and on origin is listed once, as local.
func Branches(ctx context.Context, repoPath string) ([]Branch, error) {
	out, err := Git(ctx, repoPath, "for-each-ref",
		"--format=%(refname)%09%(committerdate:unix)",
		"refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, err
	}
	byName := map[string]*Branch{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		ref, updatedText, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		updated, _ := strconv.ParseInt(updatedText, 10, 64)
		name, isLocal := strings.CutPrefix(ref, "refs/heads/")
		if !isLocal {
			name, _ = strings.CutPrefix(ref, "refs/remotes/origin/")
			if name == "HEAD" {
				continue
			}
		}
		b, seen := byName[name]
		if !seen {
			b = &Branch{Name: name, Remote: true, CheckedOutIn: []Worktree{}}
			byName[name] = b
		}
		if isLocal {
			b.Remote = false
		}
		b.Updated = max(b.Updated, updated)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	checkedOut, err := checkedOutIn(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defaultBranch := originDefaultBranch(ctx, repoPath)
	result := make([]Branch, 0, len(byName))
	for name, b := range byName {
		b.CheckedOutIn = append(b.CheckedOutIn, checkedOut[name]...)
		b.Snapshot = isSnapshotBranch(name, defaultBranch)
		result = append(result, *b)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Updated != result[j].Updated {
			return result[i].Updated > result[j].Updated
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

func originDefaultBranch(ctx context.Context, repoPath string) string {
	ref, _ := Git(ctx, repoPath, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	return strings.TrimPrefix(strings.TrimSpace(ref), "refs/remotes/origin/")
}

func isSnapshotBranch(branch, defaultBranch string) bool {
	if defaultBranch == "" {
		return branch == "main" || branch == "master"
	}
	return branch == defaultBranch
}

// SnapshotRef returns the default branch's local ref, or its origin ref when
// there is no local branch. Overlays use it without checking out the branch.
func SnapshotRef(ctx context.Context, repoPath, branch string) string {
	if !isSnapshotBranch(branch, originDefaultBranch(ctx, repoPath)) {
		return ""
	}
	return branchRef(ctx, repoPath, branch)
}

func branchRef(ctx context.Context, repoPath, branch string) string {
	for _, prefix := range []string{"refs/heads/", "refs/remotes/origin/"} {
		ref := prefix + branch
		if _, err := Git(ctx, repoPath, "show-ref", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return ""
}

// AddWorktree creates a linked checkout and reports whether its HEAD is a
// detached snapshot of the default branch.
func AddWorktree(ctx context.Context, repo, path, branch string) (output string, snapshot bool, err error) {
	originDefault := originDefaultBranch(ctx, repo)
	ref := branchRef(ctx, repo, branch)
	snapshot = ref != "" && isSnapshotBranch(branch, originDefault)
	args := []string{"worktree", "add"}
	switch {
	case snapshot:
		args = append(args, "--detach", path, ref)
	case strings.HasPrefix(ref, "refs/heads/"):
		args = append(args, path, branch)
	case ref != "":
		args = append(args, "--track", "-b", branch, path, ref)
	default:
		base := "HEAD"
		if originDefault != "" {
			base = "refs/remotes/origin/" + originDefault
		}
		args = append(args, "-b", branch, path, base)
	}
	output, err = Git(ctx, repo, args...)
	return output, snapshot, err
}

func checkedOutIn(ctx context.Context, repoPath string) (map[string][]Worktree, error) {
	wts, err := ListWorktrees(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	out := map[string][]Worktree{}
	for _, wt := range wts {
		if wt.Branch != "" {
			out[wt.Branch] = append(out[wt.Branch], wt)
		}
	}
	return out, nil
}
