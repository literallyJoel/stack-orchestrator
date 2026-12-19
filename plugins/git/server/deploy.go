package main

import (
	"context"
	"maps"
	"slices"
)

// DeployChanges are the commits a rollout of gitRef would ship: in each repo
// the stack's current rollout put on a commit, what gitRef has beyond that
// commit. With no gitRef it is each repo's default branch on origin, which is
// what the stack's next rollout would most likely take. A stack with no
// rollout has none to compare, so it returns nothing.
func (s *Service) DeployChanges(ctx context.Context, stack, gitRef string) ([]RepoChanges, error) {
	var status struct {
		Current *struct {
			Commits map[string]string `json:"commits"`
		} `json:"current"`
	}
	if err := s.core.Call(ctx, "deploy.Status", &status, stack); err != nil {
		return nil, err
	}
	out := []RepoChanges{}
	if status.Current == nil {
		return out, nil
	}
	repos, err := s.repos(ctx)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(status.Current.Commits)) {
		r := repoNamed(repos, name)
		head := gitRef
		if head == "" {
			head = r.DefaultBranch
			if r.Origin != "" {
				head = "origin/" + head
			}
		}
		out = append(out, s.compare(ctx, r, status.Current.Commits[name], head))
	}
	return out, nil
}
