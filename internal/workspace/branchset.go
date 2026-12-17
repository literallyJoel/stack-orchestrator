package workspace

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// BranchStart is where a new branch starts in one repo.
type BranchStart struct {
	Repo Repo
	// Base is the commit the branch starts at, by any name git accepts, or ""
	// for the repo's default branch (BaseRef).
	Base string
}

// BranchSet is one new branch name, checked and ready to create in several
// repos.
type BranchSet struct {
	name    string
	targets []branchTarget
}

// The rollback must compare against exactly the hash used for creation.
type branchTarget struct {
	Repo
	commit string
}

// PlanBranchSet checks that name is a valid branch name that none of the repos
// has yet, and resolves each start's base, so that Create is unlikely to fail.
func PlanBranchSet(ctx context.Context, name string, starts []BranchStart) (BranchSet, error) {
	if err := ValidBranchName(ctx, name); err != nil {
		return BranchSet{}, err
	}
	if len(starts) == 0 {
		return BranchSet{}, errors.New("choose at least one repo")
	}
	set := BranchSet{name: name}
	for _, s := range starts {
		if refExists(ctx, s.Repo.Path, "refs/heads/"+name) {
			return BranchSet{}, fmt.Errorf("%s already has a branch %s", s.Repo.Name, name)
		}
		base := s.Base
		if base == "" {
			if base = BaseRef(ctx, s.Repo.Path); base == "" {
				return BranchSet{}, fmt.Errorf("%s has no default branch; choose a base", s.Repo.Name)
			}
		}
		commit, err := resolveCommit(ctx, s.Repo.Path, base)
		if err != nil {
			return BranchSet{}, fmt.Errorf("%s: %w", s.Repo.Name, err)
		}
		set.targets = append(set.targets, branchTarget{s.Repo, commit})
	}
	return set, nil
}

// Create makes the branch in every repo, without checking it out and with no
// upstream until it is pushed. If one fails, the ones already made are
// removed again, so it creates all or none.
func (s BranchSet) Create(ctx context.Context, log func(string)) error {
	ref := "refs/heads/" + s.name
	for i, target := range s.targets {
		if _, err := Git(ctx, target.Path, "branch", "--no-track", s.name, target.commit); err != nil {
			for _, created := range s.targets[:i] {
				if _, undo := Git(context.WithoutCancel(ctx), created.Path, "update-ref", "-d", ref, created.commit); undo != nil {
					log(fmt.Sprintf("could not remove %s from %s again: %v", s.name, created.Name, undo))
				}
			}
			return fmt.Errorf("could not create %s in %s, so it was created in no repo: %w", s.name, target.Name, err)
		}
		log(fmt.Sprintf("created %s in %s at %.12s", s.name, target.Name, target.commit))
	}
	return nil
}

// resolveCommit returns the full hash of the commit rev names.
func resolveCommit(ctx context.Context, repoPath, rev string) (string, error) {
	out, err := Git(ctx, repoPath, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("no commit %s", rev)
	}
	return strings.TrimSpace(out), nil
}

// BranchDeletion holds the exact local branch checked during batch preflight.
type BranchDeletion struct {
	repoPath, branch, tip string
}

func checkBranchTip(ctx context.Context, repoPath, branch, expected string) (string, error) {
	out, err := Git(ctx, repoPath, "show-ref", "--verify", "--hash", "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("there is no local branch %s", branch)
	}
	tip := strings.TrimSpace(out)
	if expected != "" && tip != expected {
		return "", fmt.Errorf("%s changed since it was reviewed. Refresh and check it again", branch)
	}
	return tip, nil
}

// PlanBranchDeletion checks the reviewed tip when supplied. Even callers
// without a preview get the same protection while the job is queued.
func PlanBranchDeletion(ctx context.Context, repoPath, branch, expectedTip string, unpushedConfirmed bool) (BranchDeletion, error) {
	d := BranchDeletion{repoPath, branch, expectedTip}
	tip, err := checkBranchTip(ctx, repoPath, branch, expectedTip)
	if err != nil {
		return BranchDeletion{}, err
	}
	d.tip = tip
	held, err := checkedOutIn(ctx, repoPath)
	if err != nil {
		return BranchDeletion{}, err
	}
	if wts := held[branch]; len(wts) > 0 {
		return BranchDeletion{}, fmt.Errorf("%s is checked out in %s", branch, wts[0].Path)
	}
	if !unpushedConfirmed {
		n, err := Unpushed(ctx, repoPath, tip)
		if err != nil {
			return BranchDeletion{}, err
		}
		if n > 0 {
			return BranchDeletion{}, fmt.Errorf("%s has %d unpushed commit(s); confirm to delete it anyway", branch, n)
		}
	}
	return d, nil
}

func (d BranchDeletion) Delete(ctx context.Context) error {
	if _, err := checkBranchTip(ctx, d.repoPath, d.branch, d.tip); err != nil {
		return err
	}
	// Git also checks worktrees opened since preflight and removes the branch's tracking configuration.
	_, err := Git(ctx, d.repoPath, "branch", "-D", "--end-of-options", d.branch)
	return err
}

// Unpushed counts the commits of rev that are on no branch of origin. Every
// commit counts in a repo with no origin.
func Unpushed(ctx context.Context, dir, rev string) (int, error) {
	return countCommits(ctx, dir, rev, "--not", "--remotes=origin")
}

func countCommits(ctx context.Context, dir string, revisions ...string) (int, error) {
	out, err := Git(ctx, dir, append([]string{"rev-list", "--count"}, revisions...)...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}
