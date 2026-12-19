package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// Strategies keeping an overlay up to date can use.
const (
	rebase = "rebase"
	merge  = "merge"
)

// SyncPreview is what keeping an overlay up to date would do, as far as it can
// be told without doing it.
type SyncPreview struct {
	// Strategy is what the plugin's settings choose when none is given.
	Strategy string     `json:"strategy"`
	Repos    []RepoSync `json:"repos"`
}

// RepoSync is one repo of an overlay: how far its branch is behind the base,
// and whether bringing the base in would conflict.
type RepoSync struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Base is the ref the branch is brought up to date with.
	Base      string   `json:"base"`
	Behind    int      `json:"behind"`
	Clean     bool     `json:"clean"`
	Conflicts []string `json:"conflicts,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// strategy is the one the settings choose, or rebase.
func (s *Service) strategy() (string, error) {
	set, err := s.settings()
	if err != nil || set.SyncStrategy == "" {
		return rebase, err
	}
	return set.SyncStrategy, nil
}

// SyncPreview checks each of the overlay's repos, as git merge-tree does for
// any strategy, without changing anything.
func (s *Service) SyncPreview(ctx context.Context, overlay string) (SyncPreview, error) {
	o, err := s.overlay(ctx, overlay)
	if err != nil {
		return SyncPreview{}, err
	}
	strategy, err := s.strategy()
	if err != nil {
		return SyncPreview{}, err
	}
	preview := SyncPreview{Strategy: strategy, Repos: make([]RepoSync, len(o.Repos))}
	for i, r := range o.Repos {
		rs := RepoSync{Repo: r.Repo, Branch: r.Branch}
		var check struct {
			Base      string   `json:"base"`
			Clean     bool     `json:"clean"`
			Conflicts []string `json:"conflicts"`
		}
		err := s.core.Call(ctx, "repos.checkMerge", &check, map[string]any{"repo": r.Repo, "head": r.Branch})
		if err == nil {
			rs.Behind, err = s.behind(ctx, r.Repo, r.Branch, check.Base)
		}
		if err != nil {
			rs.Error = err.Error()
		}
		rs.Base, rs.Clean, rs.Conflicts = check.Base, check.Clean, check.Conflicts
		preview.Repos[i] = rs
	}
	return preview, nil
}

func (s *Service) behind(ctx context.Context, repo, branch, base string) (int, error) {
	var comparison struct {
		TotalCommits int `json:"totalCommits"`
	}
	err := s.compareRefs(ctx, repo, branch, base, &comparison)
	return comparison.TotalCommits, err
}

// SyncOverlay brings the base into each of the overlay's branches in its
// worktrees, by strategy, "rebase" or "merge", or the one the settings choose
// when it is empty, as a job. The core checks every repo for conflicts first
// and changes nothing if any would. It never pushes.
func (s *Service) SyncOverlay(ctx context.Context, overlay, strategy string) (pluginsdk.Job, error) {
	if strategy == "" {
		var err error
		if strategy, err = s.strategy(); err != nil {
			return pluginsdk.Job{}, err
		}
	}
	if strategy != rebase && strategy != merge {
		return pluginsdk.Job{}, fmt.Errorf("strategy is %q, not %s or %s", strategy, rebase, merge)
	}
	return s.start(ctx, "overlays.sync", map[string]any{"id": overlay, "strategy": strategy})
}

// Unpushed measures loss when leaving a worktree. Ahead measures what a push
// would add to the matching remote branch, even if main already has it.
type UnpushedRepo struct {
	Repo     string `json:"repo"`
	Branch   string `json:"branch"`
	Tip      string `json:"tip"`
	Unpushed int    `json:"unpushed"`
	Ahead    int    `json:"ahead"`
}

// Unpushed counts, in each worktree the overlay has, the commits that are on
// no branch of origin.
func (s *Service) Unpushed(ctx context.Context, overlay string) ([]UnpushedRepo, error) {
	var out struct {
		Repos []UnpushedRepo `json:"repos"`
	}
	err := s.core.Call(ctx, "overlays.unpushed", &out, map[string]any{"id": overlay})
	return out.Repos, err
}

type PushTarget struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Tip    string `json:"tip"`
}

// PushReviewed checks the whole confirmation before starting the first job.
func (s *Service) PushReviewed(ctx context.Context, overlay string, branches []PushTarget, forceWithLease bool) ([]string, error) {
	if len(branches) == 0 {
		return nil, fmt.Errorf("choose branches to push")
	}
	return s.pushOverlay(ctx, overlay, forceWithLease, branches)
}

// PushOverlay pushes the overlay's branches that have commits origin lacks,
// one at a time, and returns the repos it pushed. With forceWithLease it may
// replace what origin has, as a rebased branch needs; origin keeps anything it
// has that this repo never saw. It stops at the first repo that fails.
func (s *Service) PushOverlay(ctx context.Context, overlay string, forceWithLease bool) ([]string, error) {
	return s.pushOverlay(ctx, overlay, forceWithLease, nil)
}

func (s *Service) pushOverlay(ctx context.Context, overlay string, forceWithLease bool, reviewed []PushTarget) ([]string, error) {
	unpushed, err := s.Unpushed(ctx, overlay)
	if err != nil {
		return nil, err
	}
	o, err := s.overlay(ctx, overlay)
	if err != nil {
		return nil, err
	}
	targets := make([]PushTarget, 0, len(unpushed))
	for _, r := range unpushed {
		// The unreviewed CLI method only publishes work missing from all of origin.
		count := r.Unpushed
		if reviewed != nil {
			count = r.Ahead
		}
		if count == 0 {
			continue
		}
		if r.Branch == "" || !slices.Contains(o.Repos, overlayRepo{Repo: r.Repo, Branch: r.Branch}) {
			return nil, fmt.Errorf("the %s worktree is not on the saved branch of %s. Switch back to that branch before pushing", r.Repo, overlay)
		}
		targets = append(targets, PushTarget{r.Repo, r.Branch, r.Tip})
	}
	if reviewed != nil && !slices.Equal(targets, reviewed) {
		return nil, fmt.Errorf("Branches changed since your review. Nothing was pushed. Check the updated list and try again.")
	}
	pushed := []string{}
	for _, r := range targets {
		err := s.runJob(ctx, "repos.push", map[string]any{"repo": r.Repo, "branch": r.Branch, "expectedTip": r.Tip, "forceWithLease": forceWithLease})
		if err != nil {
			if len(pushed) > 0 {
				return nil, fmt.Errorf("Already pushed %s. Stopped at %s. %w", strings.Join(pushed, ", "), r.Repo, err)
			}
			return nil, fmt.Errorf("%s: %w", r.Repo, err)
		}
		pushed = append(pushed, r.Repo)
	}
	return pushed, nil
}
