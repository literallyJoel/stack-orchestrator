package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// NewPullRequestOf is a pull request to open from a branch of one of the
// workspace's repos.
type NewPullRequestOf struct {
	Repo  string `json:"repo"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	// Branch is the local branch to open it from, which must be pushed.
	Branch string `json:"branch"`
	// Base is the branch to merge into: the repo's default branch when empty.
	Base  string `json:"base,omitempty"`
	Draft bool   `json:"draft,omitempty"`
}

// OpenPullRequest opens a pull request on the forge for a branch that has been
// pushed. It does not push: that is a step of its own, which asks first.
func (s *Service) OpenPullRequest(ctx context.Context, in NewPullRequestOf) (PullRequest, error) {
	if strings.TrimSpace(in.Title) == "" {
		return PullRequest{}, errors.New("a pull request needs a title")
	}
	repos, err := s.repos(ctx)
	if err != nil {
		return PullRequest{}, err
	}
	r := repoNamed(repos, in.Repo)
	forgeRepo, ok := s.forge.Repo(r.Origin)
	if !ok {
		return PullRequest{}, fmt.Errorf("%s has no origin on GitHub, so there is nowhere to open a pull request", in.Repo)
	}
	base := in.Base
	if base == "" {
		base = r.DefaultBranch
	}
	local := "refs/heads/" + in.Branch
	tip, err := s.pullRequestTip(ctx, in.Repo, in.Base, local)
	if err != nil {
		return PullRequest{}, err
	}
	if tip == "" {
		return PullRequest{}, fmt.Errorf("%s has no commits beyond %s, so there is nothing to open a pull request for", in.Branch, base)
	}
	// GitHub opens the named branch, even if the local commit is reachable
	// elsewhere on origin. Compare both tips against the same base.
	remote, err := s.pullRequestTip(ctx, in.Repo, in.Base, "refs/remotes/origin/"+in.Branch)
	if err != nil {
		return PullRequest{}, fmt.Errorf("cannot verify origin/%s. Fetch the branch or push it first: %w", in.Branch, err)
	}
	if remote != tip {
		return PullRequest{}, fmt.Errorf("%s of %s differs from origin. Review the branch and push it first", in.Branch, in.Repo)
	}
	token, err := s.forgeToken(ctx)
	if err != nil {
		return PullRequest{}, err
	}
	pr, err := s.forge.CreatePullRequest(ctx, token, forgeRepo, NewPullRequest{Title: in.Title, Body: in.Body, Branch: in.Branch, Base: base, Draft: in.Draft})
	if err != nil {
		return PullRequest{}, err
	}
	s.pulls.invalidate(forgeRepo)
	return pr, nil
}

func (s *Service) pullRequestTip(ctx context.Context, repo, base, branch string) (string, error) {
	var comparison struct {
		Commits []struct {
			Hash string `json:"hash"`
		} `json:"commits"`
	}
	if err := s.compareRefs(ctx, repo, base, branch, &comparison); err != nil {
		return "", err
	}
	if len(comparison.Commits) == 0 {
		return "", nil
	}
	return comparison.Commits[0].Hash, nil
}
