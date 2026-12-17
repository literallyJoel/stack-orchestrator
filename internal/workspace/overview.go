package workspace

import "context"

// RepoOverview is a repo's row on a workspace-wide status board: what its
// checkouts share, and each checkout's state.
type RepoOverview struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	DefaultBranch string `json:"defaultBranch"`
	// Origin is origin's URL (OriginURL), or "" when the repo has none.
	Origin string `json:"origin"`
	// FetchedAt is when origin was last fetched, in Unix seconds, or 0.
	FetchedAt int64 `json:"fetchedAt"`
	// Stashes counts the repo's stashes, which its worktrees share.
	Stashes int `json:"stashes"`
	// Checkouts are the main checkout, then each worktree.
	Checkouts []CheckoutStatus `json:"checkouts"`
	Error     string           `json:"error,omitempty"`
}

// CheckoutStatus is one checkout of a repo: the main one or a worktree.
type CheckoutStatus struct {
	Path    string `json:"path"`
	Main    bool   `json:"main"`
	Missing bool   `json:"missing"`
	Locked  bool   `json:"locked,omitempty"`
	// Overlay names the overlay that manages the worktree, when it is one.
	Overlay string `json:"overlay,omitempty"`
	CheckoutState
	LastCommit *Commit `json:"lastCommit,omitempty"`
	Error      string  `json:"error,omitempty"`
}

// OverviewAll reads every repo's overview, a few repos at a time, in input
// order.
func OverviewAll(ctx context.Context, repos []Repo) []RepoOverview {
	out := make([]RepoOverview, len(repos))
	ReadRepos(len(repos), func(i int) { out[i] = Overview(ctx, repos[i]) })
	return out
}

// Overview reads a repo and each of its checkouts. A checkout whose folder is
// missing is listed without its state.
func Overview(ctx context.Context, repo Repo) RepoOverview {
	o := RepoOverview{
		Name: repo.Name, Path: repo.Path, Checkouts: []CheckoutStatus{},
		DefaultBranch: DefaultBranch(ctx, repo.Path), Origin: OriginURL(ctx, repo.Path), FetchedAt: lastFetch(ctx, repo.Path),
	}
	wts, err := ListWorktrees(ctx, repo.Path)
	if err == nil {
		var stashes []Stash
		stashes, err = Stashes(ctx, repo.Path)
		o.Stashes = len(stashes)
	}
	if err != nil {
		o.Error = err.Error()
		return o
	}
	for _, wt := range wts {
		c := CheckoutStatus{Path: wt.Path, Main: wt.Main, Missing: wt.Missing, Locked: wt.Locked}
		if !wt.Missing {
			readCheckout(ctx, &c)
		}
		o.Checkouts = append(o.Checkouts, c)
	}
	return o
}

func readCheckout(ctx context.Context, c *CheckoutStatus) {
	state, err := readCheckoutState(ctx, c.Path)
	if err != nil {
		c.Error = err.Error()
		return
	}
	c.CheckoutState = state
	// A repo with no commits yet has no last commit to show.
	if last, err := LastCommit(ctx, c.Path); err == nil {
		c.LastCommit = &last
	}
}
