package server

import (
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// StackCheckout is the checkout a stack runs one of its repos from.
type StackCheckout struct {
	Repo string `json:"repo"`
	// Overlay names the overlay whose worktree supplies the repo, or is "" for
	// the repo's main checkout.
	Overlay string `json:"overlay"`
	Path    string `json:"path"`
	// Branch is the branch checked out, or "" when HEAD is detached.
	Branch    string `json:"branch"`
	OnDefault bool   `json:"onDefault"`
	Changed   int    `json:"changed"`
	Ahead     int    `json:"ahead"`
	Behind    int    `json:"behind"`
	Error     string `json:"error,omitempty"`
}

// Checkouts lists the checkout each repo mapped to the stack's services runs
// from, by repo name.
func (s *StackService) Checkouts(id string) ([]StackCheckout, error) {
	r, err := s.d.running(id)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, repos := range r.stack.ServiceRepos {
		names = append(names, repos...)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	ctx, cancel := requestContext()
	defer cancel()
	if len(names) == 0 {
		return []StackCheckout{}, nil
	}
	canonical, err := reposByName(r.root)
	if err != nil {
		return nil, err
	}
	out := make([]StackCheckout, len(names))
	workspace.ReadRepos(len(names), func(i int) {
		name := names[i]
		checkout := StackCheckout{Repo: name, Path: workspace.RepoPath(r.root, name)}
		if r.overlay != nil && r.overlay.HasRepo(name) {
			checkout.Overlay, checkout.Path = r.overlay.ID, overlay.WorktreePath(r.root, r.overlay.ID, name)
		}
		repo, ok := canonical[name]
		if !ok {
			checkout.Error = fmt.Sprintf("%s is not a repo in the workspace", name)
			out[i] = checkout
			return
		}
		status := workspace.InspectCheckout(ctx, workspace.Repo{Name: name, Path: checkout.Path})
		checkout.Branch, checkout.Changed, checkout.Ahead, checkout.Behind, checkout.Error =
			status.Branch, status.Changed, status.Ahead, status.Behind, status.Error
		checkout.OnDefault = status.Branch != "" && status.Branch == workspace.DefaultBranch(ctx, repo.Path)
		out[i] = checkout
	})
	return out, nil
}
