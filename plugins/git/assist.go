package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// Agent-assisted actions, the feature agentAssist, which needs the Agents
// plugin. Each runs one of its command-line agents with agents.RunPrompt, as a
// job of its own, so the run's output is in the jobs panel. What only reads
// runs in the most restrictive mode, where the agent may not change anything;
// helping with conflicts, which must edit files and run git, runs in Auto.

// ask runs the agent the settings choose on the prompt, in the folder, in the
// run mode, and returns what it printed.
func (s *Service) ask(ctx context.Context, title, folder, mode, prompt string) (string, error) {
	if err := s.assist(); err != nil {
		return "", err
	}
	if folder == "" {
		return "", errors.New("the repository is missing from the workspace")
	}
	set, err := s.settings()
	if err != nil {
		return "", err
	}
	var job pluginsdk.Job
	if err := s.core.Call(ctx, "jobs.start", &job, title); err != nil {
		return "", err
	}
	err = s.core.Call(ctx, "agents.RunPrompt", nil, set.AssistAgent, folder, mode, "", prompt, job.ID)
	var lines []string
	if err == nil {
		err = s.core.Call(ctx, "jobs.output", &lines, map[string]any{"id": job.ID})
	}
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	// A job the user cancelled has already ended.
	_ = s.core.Call(ctx, "jobs.finish", nil, job.ID, failure)
	return strings.TrimSpace(strings.Join(lines, "\n")), err
}

// PullRequestDraft is a title and description an agent wrote.
type PullRequestDraft struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// DraftPullRequest has an agent write the title and description of a pull
// request for the repo's branch, from its commits and changes against the
// repo's default branch. The agent changes nothing.
func (s *Service) DraftPullRequest(ctx context.Context, repoName, branch string) (PullRequestDraft, error) {
	repos, err := s.repos(ctx)
	if err != nil {
		return PullRequestDraft{}, err
	}
	r := repoNamed(repos, repoName)
	var comparison struct {
		Base string `json:"base"`
	}
	if err := s.compareRefs(ctx, repoName, "", branch, &comparison); err != nil {
		return PullRequestDraft{}, err
	}
	prompt := fmt.Sprintf(`Write a pull request for the branch %q of this repository, against %s.
Read what it changes with git (git log of %s..%s and git diff of %s...%s), and change nothing.
Answer with the title alone on the first line, a blank line, then the description in Markdown:
what changed and why, in plain words, and anything a reviewer should look at first.`, branch, r.DefaultBranch, comparison.Base, branch, comparison.Base, branch)
	out, err := s.ask(ctx, fmt.Sprintf("draft a pull request for %s of %s", branch, repoName), r.Path, runmode.Supervised, prompt)
	if err != nil {
		return PullRequestDraft{}, err
	}
	return parseDraft(out)
}

// parseDraft reads an agent's answer: the title is the first line, less any
// Markdown heading mark, and the description the rest.
func parseDraft(answer string) (PullRequestDraft, error) {
	title, body, _ := strings.Cut(strings.TrimSpace(answer), "\n")
	title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(title), "#"))
	if title == "" {
		return PullRequestDraft{}, errors.New("the agent wrote no title")
	}
	return PullRequestDraft{Title: title, Body: strings.TrimSpace(body)}, nil
}

// SummariseOverlay has an agent describe what the overlay's branches change in
// plain words, from the commits and files git.Changes gives. The agent
// changes nothing.
func (s *Service) SummariseOverlay(ctx context.Context, overlay string) (string, error) {
	changes, err := s.Changes(ctx, overlay)
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "", fmt.Errorf("overlay %s has no repos", overlay)
	}
	repos, err := s.repos(ctx)
	if err != nil {
		return "", err
	}
	facts, err := json.Marshal(changes)
	if err != nil {
		return "", err
	}
	prompt := fmt.Sprintf(`Summarise in plain words what the overlay %q changes across its repos, for someone who has not seen it:
what each repo's branch does and how the repos' changes fit together. Keep it short, and change nothing.
Each repo's commits and changed files, against its default branch, as JSON:
%s`, overlay, facts)
	summary, err := s.ask(ctx, "summarise "+overlay, repoNamed(repos, changes[0].Repo).Path, runmode.Supervised, prompt)
	if err == nil && summary == "" {
		return "", errors.New("the agent returned no summary")
	}
	return summary, err
}

// The board caches repos.overview. Check live state before allowing an
// agent to edit, and again before reporting a successful resolution.
func (s *Service) conflictWorktree(ctx context.Context, overlay string, rs RepoSync) (string, error) {
	var changes struct {
		Path   string `json:"path"`
		Status string `json:"status"`
	}
	if err := s.core.Call(ctx, "overlays.changes", &changes, map[string]any{"id": overlay, "repo": rs.Repo}); err != nil {
		return "", err
	}
	if changes.Status != "" {
		return "", fmt.Errorf("the %s worktree has uncommitted changes. Commit or stash them first", rs.Repo)
	}
	var status struct {
		Worktrees []checkout `json:"worktrees"`
	}
	if err := s.core.Call(ctx, "repos.status", &status, map[string]any{"repo": rs.Repo}); err != nil {
		return "", err
	}
	for _, wt := range status.Worktrees {
		if !wt.Missing && wt.Overlay == overlay && wt.Branch == rs.Branch {
			return changes.Path, nil
		}
	}
	return "", fmt.Errorf("the %s worktree is not on the saved branch %s", rs.Repo, rs.Branch)
}

// ResolveConflicts has an agent bring the base into each of the overlay's
// branches that would conflict, resolving the conflicts, one repo at a time,
// each in the overlay's worktree for it. It returns the repos it was run on.
// The agent may not push. The overlay's other repos are left for Keep up to
// date, which checks again.
func (s *Service) ResolveConflicts(ctx context.Context, overlay string) ([]string, error) {
	preview, err := s.SyncPreview(ctx, overlay)
	if err != nil {
		return nil, err
	}
	var helped []string
	for _, rs := range preview.Repos {
		if rs.Clean || rs.Error != "" {
			continue
		}
		path, err := s.conflictWorktree(ctx, overlay, rs)
		if err != nil {
			return helped, err
		}
		prompt := fmt.Sprintf(`This is a worktree of %s with the branch %q checked out. %s has commits it lacks, and bringing it in by %s would conflict in: %s.
Bring %s into this branch by %s and resolve each conflict so that what both sides meant to do is kept.
Check that the code still builds, and that quick tests pass where there are any.
Finish the %s so the worktree is clean. Do not push, do not switch branches, and do not discard anyone's changes.
Answer with a short account of what you resolved and how.`, rs.Repo, rs.Branch, rs.Base, preview.Strategy, strings.Join(rs.Conflicts, ", "), rs.Base, preview.Strategy, preview.Strategy)
		if _, err := s.ask(ctx, fmt.Sprintf("resolve conflicts in %s of %s", rs.Repo, overlay), path, runmode.Auto, prompt); err != nil {
			return helped, fmt.Errorf("%s: %w", rs.Repo, err)
		}
		if _, err := s.conflictWorktree(ctx, overlay, rs); err != nil {
			return helped, err
		}
		behind, err := s.behind(ctx, rs.Repo, rs.Branch, rs.Base)
		if err != nil {
			return helped, err
		}
		if behind != 0 {
			return helped, fmt.Errorf("%s still lacks commits from %s after the agent finished. Review the worktree before retrying", rs.Repo, rs.Base)
		}
		helped = append(helped, rs.Repo)
	}
	if len(helped) == 0 {
		return nil, errors.New("no repo of the overlay would conflict")
	}
	return helped, nil
}
