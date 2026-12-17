package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// oldStash is how old a stash must be to be offered for dropping.
const oldStash = 30 * 24 * time.Hour

// gitReads bounds how many repos are read at once.
const gitReads = 4

// Hygiene is what branch hygiene offers to clean up across the workspace's
// repos. It is local only: nothing here touches origin.
type Hygiene struct {
	Branches []StaleBranch `json:"branches"`
	// Worktrees are worktrees git still records whose folders are gone.
	Worktrees []StaleWorktree `json:"worktrees"`
	Stashes   []OldStash      `json:"stashes"`
	// Errors are the repos that could not be read, with why.
	Errors []string `json:"errors"`
}

// StaleBranch is a local branch that nothing needs: every commit is on the
// default branch, or its upstream is gone. Branches checked out in any
// worktree, the main checkout included, are never offered.
type StaleBranch struct {
	Repo         string `json:"repo"`
	Branch       string `json:"branch"`
	Tip          string `json:"tip,omitempty"`
	Merged       bool   `json:"merged"`
	UpstreamGone bool   `json:"upstreamGone"`
	// Unpushed is true when it has commits no branch of origin has, or they
	// could not be checked. Deleting such a branch loses them, so it needs
	// confirming for the branch itself.
	Unpushed bool  `json:"unpushed"`
	Updated  int64 `json:"updated"`
}

// StaleWorktree is a worktree git records whose folder is gone.
type StaleWorktree struct {
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	Overlay string `json:"overlay,omitempty"`
}

// OldStash is a stash older than oldStash.
type OldStash struct {
	Repo    string `json:"repo"`
	Hash    string `json:"hash"`
	Message string `json:"message"`
	Time    int64  `json:"time"`
}

// Hygiene reads every repo, a few at a time. A repo that cannot be read adds
// its error and leaves the others' answers.
func (s *Service) Hygiene(ctx context.Context) (Hygiene, error) {
	repos, err := s.repos(ctx)
	if err != nil {
		return Hygiene{}, err
	}
	perRepo := make([]Hygiene, len(repos))
	var group errgroup.Group
	group.SetLimit(gitReads)
	for i, r := range repos {
		group.Go(func() error {
			var err error
			if perRepo[i], err = s.repoHygiene(ctx, r); err != nil {
				perRepo[i].Errors = append(perRepo[i].Errors, fmt.Sprintf("%s: %v", r.Name, err))
			}
			return nil
		})
	}
	_ = group.Wait()
	all := Hygiene{Branches: []StaleBranch{}, Worktrees: []StaleWorktree{}, Stashes: []OldStash{}, Errors: []string{}}
	for _, h := range perRepo {
		all.Branches = append(all.Branches, h.Branches...)
		all.Worktrees = append(all.Worktrees, h.Worktrees...)
		all.Stashes = append(all.Stashes, h.Stashes...)
		all.Errors = append(all.Errors, h.Errors...)
	}
	return all, nil
}

// repoHygiene is what one repo offers to clean up.
func (s *Service) repoHygiene(ctx context.Context, r repo) (Hygiene, error) {
	var h Hygiene
	if r.Error != "" {
		return h, errors.New(r.Error)
	}
	for _, c := range r.Checkouts {
		if c.Missing && !c.Main && !c.Locked {
			h.Worktrees = append(h.Worktrees, StaleWorktree{Repo: r.Name, Path: c.Path, Overlay: c.Overlay})
		}
	}
	var branches []struct {
		Name         string `json:"name"`
		Tip          string `json:"tip"`
		Remote       bool   `json:"remote"`
		Snapshot     bool   `json:"snapshot"`
		Updated      int64  `json:"updated"`
		CheckedOutIn []any  `json:"checkedOutIn"`
		UpstreamGone bool   `json:"upstreamGone"`
		Merged       bool   `json:"merged"`
	}
	if err := s.core.Call(ctx, "repos.branches", &branches, map[string]any{"repo": r.Name}); err != nil {
		return h, err
	}
	for _, b := range branches {
		if b.Remote || b.Snapshot || len(b.CheckedOutIn) > 0 || !(b.Merged || b.UpstreamGone) {
			continue
		}
		stale := StaleBranch{Repo: r.Name, Branch: b.Name, Tip: b.Tip, Merged: b.Merged, UpstreamGone: b.UpstreamGone, Updated: b.Updated}
		pushed, err := s.commitPushed(ctx, r.Name, b.Tip)
		stale.Unpushed = err != nil || !pushed
		h.Branches = append(h.Branches, stale)
	}
	if r.Stashes == 0 {
		return h, nil
	}
	var stashes []struct {
		Hash    string `json:"hash"`
		Message string `json:"message"`
		Time    int64  `json:"time"`
	}
	if err := s.core.Call(ctx, "repos.stashes", &stashes, map[string]any{"repo": r.Name}); err != nil {
		return h, err
	}
	for _, st := range stashes {
		if time.Since(time.Unix(st.Time, 0)) > oldStash {
			h.Stashes = append(h.Stashes, OldStash{Repo: r.Name, Hash: st.Hash, Message: st.Message, Time: st.Time})
		}
	}
	return h, nil
}

// BranchToDelete is a local branch to delete.
type BranchToDelete struct {
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	ExpectedTip string `json:"expectedTip,omitempty"`
	// DiscardUnpushed confirms that its commits no branch of origin has may be
	// lost with it.
	DiscardUnpushed bool `json:"discardUnpushed,omitempty"`
}

// DeleteBranches deletes local branches, as a job. The core refuses all of
// them when any is checked out in a worktree, or has unpushed commits without
// DiscardUnpushed set for it.
func (s *Service) DeleteBranches(ctx context.Context, branches []BranchToDelete) (pluginsdk.Job, error) {
	return s.start(ctx, "repos.deleteBranches", map[string]any{"branches": branches})
}

// StashToDrop names a stash by its repo and hash, which stays the same while
// the stash's position shifts.
type StashToDrop struct {
	Repo string `json:"repo"`
	Hash string `json:"hash"`
}

// DropStashes drops stashes, as a job.
func (s *Service) DropStashes(ctx context.Context, stashes []StashToDrop) (pluginsdk.Job, error) {
	return s.start(ctx, "repos.dropStashes", map[string]any{"stashes": stashes})
}

// PruneWorktrees forgets the worktrees of the repos whose folders are gone, as
// a job.
func (s *Service) PruneWorktrees(ctx context.Context, repos []string) (pluginsdk.Job, error) {
	return s.start(ctx, "repos.pruneWorktrees", map[string]any{"repos": repos})
}
