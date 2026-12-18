package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/slug"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

type core interface {
	Call(ctx context.Context, method string, result any, args ...any) error
}

type Service struct {
	core     core
	forge    forge
	settings func() (settings, error)
	// assist reports why the agentAssist feature is not available, or nil.
	assist func() error

	pulls pullCache
}

// startedJob is what a core method that starts a job returns.
type startedJob struct {
	Job pluginsdk.Job `json:"job"`
	// ID is the overlay overlays.startTemporary started.
	ID string `json:"id,omitempty"`
}

func (s *Service) start(ctx context.Context, method string, args map[string]any) (pluginsdk.Job, error) {
	var started startedJob
	err := s.core.Call(ctx, method, &started, args)
	return started.Job, err
}

func (s *Service) runJob(ctx context.Context, method string, args map[string]any) error {
	job, err := s.start(ctx, method, args)
	if err != nil {
		return err
	}
	return s.wait(ctx, job)
}

func (s *Service) wait(ctx context.Context, job pluginsdk.Job) error {
	for job.Status == "running" {
		var waited startedJob
		if err := s.core.Call(ctx, "jobs.wait", &waited, map[string]any{"id": job.ID}); err != nil {
			return err
		}
		job = waited.Job
	}
	if job.Status != "succeeded" {
		return fmt.Errorf("%s %s: %s", job.Title, job.Status, job.Error)
	}
	return nil
}

// Overview is every repo and worktree in the workspace, as repos.overview
// gives them.
func (s *Service) Overview(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.core.Call(ctx, "repos.overview", &out, map[string]any{})
	return out, err
}

// FetchAll fetches every repo with an origin, as a job.
func (s *Service) FetchAll(ctx context.Context) (pluginsdk.Job, error) {
	return s.start(ctx, "repos.fetchAll", map[string]any{})
}

// UpdateAll fast-forwards the main checkout of every repo that can be, as a
// job.
func (s *Service) UpdateAll(ctx context.Context) (pluginsdk.Job, error) {
	return s.start(ctx, "repos.updateAll", map[string]any{})
}

// BranchSet is one branch to create in several repos.
type BranchSet struct {
	Branch string   `json:"branch"`
	Repos  []string `json:"repos"`
	// Base is the ref each repo's branch starts from; "" is each repo's
	// default branch.
	Base string `json:"base,omitempty"`
	// Start is "overlay" or "temporary" to start one on the branches once
	// they exist, or "" to only create them.
	Start string `json:"start,omitempty"`
}

// Started is the overlay a branch set started, and the job starting it.
type Started struct {
	Overlay string         `json:"overlay,omitempty"`
	Job     *pluginsdk.Job `json:"job,omitempty"`
}

// CreateBranchSet creates the branch in every repo of the set, or in none,
// and waits until it has. With Start, it then starts an overlay of those
// branches, named after the branch, and returns without waiting for it.
func (s *Service) CreateBranchSet(ctx context.Context, set BranchSet) (Started, error) {
	if set.Start != "" && set.Start != "overlay" && set.Start != "temporary" {
		return Started{}, fmt.Errorf("start is %q, not overlay, temporary or empty", set.Start)
	}
	err := s.runJob(ctx, "repos.createBranch", map[string]any{"branch": set.Branch, "repos": set.Repos, "base": set.Base})
	if err != nil || set.Start == "" {
		return Started{}, err
	}
	repos := make([]map[string]string, len(set.Repos))
	for i, repo := range set.Repos {
		repos[i] = map[string]string{"repo": repo, "branch": set.Branch}
	}
	if set.Start == "temporary" {
		var started startedJob
		if err := s.core.Call(ctx, "overlays.startTemporary", &started, map[string]any{"repos": repos}); err != nil {
			return Started{}, fmt.Errorf("created the branches, but could not start a temporary overlay on them: %w", err)
		}
		return Started{Overlay: started.ID, Job: &started.Job}, nil
	}
	id := slug.Slug(set.Branch)
	if err := s.core.Call(ctx, "overlays.create", nil, map[string]any{"id": id, "name": set.Branch, "repos": repos}); err != nil {
		return Started{}, fmt.Errorf("created the branches, but could not create an overlay of them: %w", err)
	}
	job, err := s.start(ctx, "overlays.activate", map[string]any{"id": id})
	if err != nil {
		return Started{}, fmt.Errorf("created the branches and overlay %s, but could not switch to it: %w", id, err)
	}
	return Started{Overlay: id, Job: &job}, nil
}

// RepoChanges is what an overlay's branch changes in one repo, against the
// repo's default branch.
type RepoChanges struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Comparison is repos.compare's answer.
	Comparison json.RawMessage `json:"comparison,omitempty"`
	// CompareURL is the forge's view of the same comparison, when origin is
	// on one the plugin knows. It shows only what has been pushed.
	CompareURL string `json:"compareUrl,omitempty"`
	Error      string `json:"error,omitempty"`
}

// repo is a repo of the workspace as repos.overview gives it.
type repo struct {
	Name          string     `json:"name"`
	Path          string     `json:"path"`
	DefaultBranch string     `json:"defaultBranch"`
	Origin        string     `json:"origin"`
	Stashes       int        `json:"stashes"`
	Checkouts     []checkout `json:"checkouts"`
	// Error is why the repo could not be read.
	Error string `json:"error"`
}

// checkout is the main checkout of a repo, or one of its worktrees.
type checkout struct {
	Path    string `json:"path"`
	Branch  string `json:"branch"`
	Main    bool   `json:"main"`
	Missing bool   `json:"missing"`
	Locked  bool   `json:"locked"`
	// Overlay is the overlay that manages the worktree.
	Overlay string `json:"overlay"`
}

func (s *Service) repos(ctx context.Context) ([]repo, error) {
	var repos []repo
	err := s.core.Call(ctx, "repos.overview", &repos, map[string]any{})
	return repos, err
}

func (s *Service) compareRefs(ctx context.Context, repo, base, head string, out any) error {
	args := map[string]any{"repo": repo, "head": head}
	if base != "" {
		args["base"] = base
	}
	return s.core.Call(ctx, "repos.compare", out, args)
}

func (s *Service) compare(ctx context.Context, r repo, base, head string) RepoChanges {
	c := RepoChanges{Repo: r.Name, Branch: head}
	if err := s.compareRefs(ctx, r.Name, base, head, &c.Comparison); err != nil {
		c.Error = err.Error()
	}
	if base == "" {
		base = r.DefaultBranch
	}
	if forgeRepo, ok := s.forge.Repo(r.Origin); ok && base != "" {
		c.CompareURL = s.forge.CompareURL(forgeRepo, base, head)
	}
	return c
}

// Changes compares each of the overlay's branches with its repo's default
// branch. A repo that cannot be compared has its error instead.
func (s *Service) Changes(ctx context.Context, overlay string) ([]RepoChanges, error) {
	o, err := s.overlay(ctx, overlay)
	if err != nil {
		return nil, err
	}
	repos, err := s.repos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RepoChanges, len(o.Repos))
	for i, r := range o.Repos {
		out[i] = s.compare(ctx, repoNamed(repos, r.Repo), "", r.Branch)
	}
	return out, nil
}

// repoNamed finds the repo with the name, or has only the name when the
// workspace has none such.
func repoNamed(repos []repo, name string) repo {
	if i := slices.IndexFunc(repos, func(r repo) bool { return r.Name == name }); i >= 0 {
		return repos[i]
	}
	return repo{Name: name}
}

// overlayInfo is an overlay as overlays.list gives it.
type overlayInfo struct {
	ID     string        `json:"id"`
	Active bool          `json:"active"`
	Repos  []overlayRepo `json:"repos"`
}

func (s *Service) overlay(ctx context.Context, id string) (overlayInfo, error) {
	var overlays []overlayInfo
	if err := s.core.Call(ctx, "overlays.list", &overlays, map[string]any{}); err != nil {
		return overlayInfo{}, err
	}
	if i := slices.IndexFunc(overlays, func(o overlayInfo) bool { return o.ID == id }); i >= 0 {
		return overlays[i], nil
	}
	return overlayInfo{}, fmt.Errorf("there is no overlay %s", id)
}

func (s *Service) commitPushed(ctx context.Context, repo, commit string) (bool, error) {
	var out struct {
		Pushed bool `json:"pushed"`
	}
	err := s.core.Call(ctx, "repos.commitPushed", &out, map[string]any{"repo": repo, "commit": commit})
	return out.Pushed, err
}
