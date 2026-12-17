package workspace

import (
	"bufio"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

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
	// Tip pins cleanup decisions to the local commit, even if origin has moved.
	Tip string `json:"tip,omitempty"`
	// Updated is the time of the branch's latest commit, in Unix seconds.
	Updated int64 `json:"updated"`
	// CheckedOutIn lists the worktrees the branch is checked out in. A missing
	// one still holds the branch until it is pruned.
	CheckedOutIn []Worktree `json:"checkedOutIn"`
	// Upstream is the ref a local branch tracks, such as refs/remotes/origin/x,
	// or "" when it tracks none. Ahead and Behind count against it.
	Upstream     string `json:"upstream,omitempty"`
	Ahead        int    `json:"ahead,omitempty"`
	Behind       int    `json:"behind,omitempty"`
	UpstreamGone bool   `json:"upstreamGone,omitempty"`
	// Merged is true when a local branch other than the default one has no
	// commit that is not on the default branch (BaseRef). A new branch with no
	// commits of its own counts as merged.
	Merged bool `json:"merged,omitempty"`
}

// Branches returns a repo's branches, most recently updated first. A branch that
// exists both locally and on origin is listed once, as local.
func Branches(ctx context.Context, repoPath string) ([]Branch, error) {
	out, err := Git(ctx, repoPath, "for-each-ref",
		"--format=%(refname)%09%(committerdate:unix)%09%(upstream)%09%(upstream:track)%09%(objectname)",
		"refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, err
	}
	merged, err := mergedBranches(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	byName := map[string]*Branch{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		if len(fields) != 5 {
			continue
		}
		ref := fields[0]
		updated, _ := strconv.ParseInt(fields[1], 10, 64)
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
			b.Tip = fields[4]
			b.Upstream, b.Merged = fields[2], merged[name]
			b.Ahead, b.Behind, b.UpstreamGone = parseTrack(fields[3])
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

// parseTrack reads for-each-ref's %(upstream:track), such as "[ahead 1,
// behind 2]" or "[gone]".
func parseTrack(track string) (ahead, behind int, gone bool) {
	if track == "[gone]" {
		return 0, 0, true
	}
	for part := range strings.SplitSeq(strings.Trim(track, "[]"), ", ") {
		if n, ok := strings.CutPrefix(part, "ahead "); ok {
			ahead, _ = strconv.Atoi(n)
		} else if n, ok := strings.CutPrefix(part, "behind "); ok {
			behind, _ = strconv.Atoi(n)
		}
	}
	return ahead, behind, false
}

// mergedBranches returns the local branches, other than the default one,
// whose every commit is on the default branch.
func mergedBranches(ctx context.Context, repoPath string) (map[string]bool, error) {
	base := BaseRef(ctx, repoPath)
	if base == "" {
		return nil, nil
	}
	out, err := Git(ctx, repoPath, "for-each-ref", "--format=%(refname:lstrip=2)", "--merged="+base, "refs/heads")
	if err != nil {
		return nil, err
	}
	merged := map[string]bool{}
	for name := range strings.Lines(out) {
		merged[strings.TrimSpace(name)] = true
	}
	delete(merged, DefaultBranch(ctx, repoPath))
	return merged, nil
}

func originDefaultBranch(ctx context.Context, repoPath string) string {
	ref, _ := Git(ctx, repoPath, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	return strings.TrimPrefix(strings.TrimSpace(ref), "refs/remotes/origin/")
}

// DefaultBranch returns the repo's default branch: the one origin's HEAD names,
// or main or master when origin names none. It is "" when neither exists.
func DefaultBranch(ctx context.Context, repoPath string) string {
	if name := originDefaultBranch(ctx, repoPath); name != "" {
		return name
	}
	for _, name := range []string{"main", "master"} {
		if branchRef(ctx, repoPath, name) != "" {
			return name
		}
	}
	return ""
}

// BaseRef returns the ref of the repo's default branch that work is compared
// with and brought up to date from: origin's, which a merged pull request
// reaches first, or the local branch when origin has none. It is "" when the
// repo has no default branch.
func BaseRef(ctx context.Context, repoPath string) string {
	name := DefaultBranch(ctx, repoPath)
	if name == "" {
		return ""
	}
	for _, ref := range []string{"refs/remotes/origin/" + name, "refs/heads/" + name} {
		if refExists(ctx, repoPath, ref) {
			return ref
		}
	}
	return ""
}

func refExists(ctx context.Context, repoPath, ref string) bool {
	_, err := Git(ctx, repoPath, "show-ref", "--verify", "--quiet", ref)
	return err == nil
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
		if ref := prefix + branch; refExists(ctx, repoPath, ref) {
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

// Landing describes whether a branch's work has reached the default branch.
type Landing struct {
	// Merged is true when the branch has its own upstream and every commit on
	// it is on the default branch.
	Merged bool `json:"merged,omitempty"`
	// UpstreamGone is true when the branch's upstream was deleted on origin,
	// which usually happens when its pull request is merged.
	UpstreamGone bool `json:"upstreamGone,omitempty"`
}

// BranchLanding reports whether branch looks finished. Only a branch with its
// own upstream is reported, so new work that still shares the default branch's
// tip is not mistaken for merged work.
func BranchLanding(ctx context.Context, repoPath, branch string) Landing {
	defaultBranch := DefaultBranch(ctx, repoPath)
	if branch == "" || branch == defaultBranch {
		return Landing{}
	}
	out, err := Git(ctx, repoPath, "for-each-ref", "--format=%(upstream)%09%(upstream:track)", "refs/heads/"+branch)
	upstream, track, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if err != nil || upstream == "" {
		return Landing{}
	}
	if track == "[gone]" {
		return Landing{UpstreamGone: true}
	}
	// New branches track the default branch they started from until pushed.
	if defaultBranch == "" || upstream == "refs/remotes/origin/"+defaultBranch || upstream == "refs/heads/"+defaultBranch {
		return Landing{}
	}
	_, err = Git(ctx, repoPath, "merge-base", "--is-ancestor", "refs/heads/"+branch, BaseRef(ctx, repoPath))
	return Landing{Merged: err == nil}
}
