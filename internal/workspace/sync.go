package workspace

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// SyncStrategy is how a branch is brought up to date with its base.
type SyncStrategy string

const (
	// Rebase replays the branch's commits onto the base, rewriting them.
	Rebase SyncStrategy = "rebase"
	// Merge adds a merge commit of the base to the branch.
	Merge SyncStrategy = "merge"
)

// Sync brings the branch checked out at dir up to date with base. When git
// stops part way, at a conflict for instance, the rebase or merge is aborted,
// so the checkout is left as it was.
func Sync(ctx context.Context, dir, base string, strategy SyncStrategy, log func(string)) error {
	args := []string{"rebase", base}
	if strategy == Merge {
		args = []string{"merge", "--no-edit", base}
	}
	out, err := Git(ctx, dir, args...)
	jobs.LogLines(out, log)
	if err != nil {
		if _, abort := Git(context.WithoutCancel(ctx), dir, args[0], "--abort"); abort != nil {
			log(fmt.Sprintf("could not abort the %s: %v", args[0], abort))
		}
		return fmt.Errorf("the %s stopped and was undone: %w", args[0], err)
	}
	return nil
}

// PushStatus separates commits at risk of being lost from commits missing
// on the destination branch. A fast-forward from origin/main can be the latter only.
type PushStatus struct {
	Branch   string `json:"branch"`
	Tip      string `json:"tip"`
	Unpushed int    `json:"unpushed"`
	Ahead    int    `json:"ahead"`
}

func InspectPush(ctx context.Context, dir string) (PushStatus, error) {
	tip, err := resolveCommit(ctx, dir, "HEAD")
	if err != nil {
		return PushStatus{}, err
	}
	n, err := Unpushed(ctx, dir, tip)
	if err != nil {
		return PushStatus{}, err
	}
	status := PushStatus{Branch: CurrentBranch(ctx, dir), Tip: tip, Unpushed: n, Ahead: n}
	remote := "refs/remotes/origin/" + status.Branch
	if status.Branch != "" && refExists(ctx, dir, remote) {
		status.Ahead, err = countCommits(ctx, dir, remote+".."+tip)
	}
	return status, err
}

// Push pushes a local branch to the same name on origin and makes that its
// upstream. With lease, it may replace what is on origin, as a rebased branch
// needs, but only if origin still has what this repo last saw of it and that
// is part of the local branch, so another person's push is never lost.
func Push(repoPath, branch, expectedTip string, lease bool) jobs.Func {
	args := []string{"push", "--porcelain", "--set-upstream"}
	if lease {
		args = append(args, "--force-with-lease", "--force-if-includes")
	}
	push := GitJob(repoPath, append(args, "origin", "--end-of-options", "refs/heads/"+branch+":refs/heads/"+branch)...)
	return func(ctx context.Context, log func(string)) error {
		if _, err := checkBranchTip(ctx, repoPath, branch, expectedTip); err != nil {
			return err
		}
		var rejected bool
		err := push(ctx, func(line string) {
			// Git's porcelain status marks a rejected ref with ! and a tab.
			rejected = rejected || strings.HasPrefix(line, "!\t")
			log(line)
		})
		if err != nil && rejected {
			return fmt.Errorf("Git rejected the update. Fetch and review origin/%s before retrying. See Jobs for details", branch)
		}
		return err
	}
}

// PullRequestBranch is the local branch FetchPullRequest fetches a pull
// request into.
func PullRequestBranch(number int) string { return "pr/" + strconv.Itoa(number) }

// FetchPullRequest lets Git fast-forward an earlier review. A forced refspec
// would overwrite unrelated local work when the branch name is already in use.
func FetchPullRequest(repoPath string, number int) jobs.Func {
	branch := PullRequestBranch(number)
	fetch := GitJob(repoPath, "fetch", "origin", fmt.Sprintf("refs/pull/%d/head:refs/heads/%s", number, branch))
	return func(ctx context.Context, log func(string)) error {
		if err := fetch(ctx, log); err != nil {
			return fmt.Errorf("could not fetch PR #%d into %s. If you have a local branch with that name, switch away from it and rename it to keep your work: %w", number, branch, err)
		}
		return nil
	}
}
