package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

func (s *Service) forgeToken(ctx context.Context) (string, error) {
	set, err := s.settings()
	if err != nil {
		return "", err
	}
	return githubToken(ctx, set.GitHubToken)
}

type pullCache struct {
	mu      sync.Mutex
	entries map[string]*cachedPulls
}

type cachedPulls struct {
	// Settings or gh can switch accounts without restarting the plugin.
	// Compare credentials without keeping a copy of the token.
	account [sha256.Size]byte
	ready   chan struct{}
	err     error
	at      time.Time
	pulls   []PullRequest
}

// pullsTTL is how long the forge's answers are kept. The app's views ask
// every two minutes while one is open, so several views and browsers share an
// answer and stay well inside GitHub's rate limit.
const pullsTTL = time.Minute

// RepoPullRequests are the open pull requests of one of the workspace's repos.
type RepoPullRequests struct {
	Repo         string        `json:"repo"`
	PullRequests []PullRequest `json:"pullRequests"`
	Error        string        `json:"error,omitempty"`
}

// forgeReads bounds how many repos' pull requests are read at once.
const forgeReads = 4

// PullRequests lists the open pull requests of each repo whose origin is on
// the forge. A repo whose pull requests cannot be read has its error instead.
func (s *Service) PullRequests(ctx context.Context) ([]RepoPullRequests, error) {
	repos, err := s.repos(ctx)
	if err != nil {
		return nil, err
	}
	type source struct{ local, remote string }
	var sources []source
	for _, r := range repos {
		if remote, ok := s.forge.Repo(r.Origin); ok {
			sources = append(sources, source{r.Name, remote})
		}
	}
	if len(sources) == 0 {
		return []RepoPullRequests{}, nil
	}
	token, err := s.forgeToken(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RepoPullRequests, len(sources))
	var group errgroup.Group
	group.SetLimit(forgeReads)
	for i, r := range sources {
		group.Go(func() error {
			pulls, err := s.pulls.list(ctx, s.forge, token, r.remote)
			out[i] = RepoPullRequests{Repo: r.local, PullRequests: pulls}
			if err != nil {
				out[i].Error = err.Error()
				out[i].PullRequests = []PullRequest{}
			}
			return nil
		})
	}
	_ = group.Wait()
	return out, nil
}

func (c *pullCache) invalidate(repo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, repo)
}

// claim reuses a pending or recent request for this account. Switching
// accounts or invalidating the repo detaches the old entry.
func (cache *pullCache) claim(repo string, account [sha256.Size]byte) (*cachedPulls, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]*cachedPulls{}
	}
	entry := cache.entries[repo]
	if entry != nil && entry.account == account && (entry.at.IsZero() || time.Since(entry.at) < pullsTTL) {
		return entry, false
	}
	entry = &cachedPulls{account: account, ready: make(chan struct{})}
	cache.entries[repo] = entry
	return entry, true
}

func (cache *pullCache) list(ctx context.Context, forge forge, token, repo string) ([]PullRequest, error) {
	account := sha256.Sum256([]byte(token))
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, load := cache.claim(repo, account)
		if load {
			pulls, err := forge.PullRequests(ctx, token, repo)
			cache.mu.Lock()
			entry.at, entry.pulls, entry.err = time.Now(), slices.Clone(pulls), err
			if err != nil && ctx.Err() != nil {
				entry.err = ctx.Err()
			}
			if err != nil && cache.entries[repo] == entry {
				delete(cache.entries, repo)
			}
			close(entry.ready)
			cache.mu.Unlock()
			return pulls, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-entry.ready:
			// The reader making the request may have closed its view.
			if entry.err == context.Canceled || entry.err == context.DeadlineExceeded {
				continue
			}
			return slices.Clone(entry.pulls), entry.err
		}
	}
}

// PickedPullRequest names a pull request by its repo and number.
type PickedPullRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// OverlaySource is what the New overlay dialogs fill in (ui-sdk.md,
// "overlay.source").
type OverlaySource struct {
	Name  string        `json:"name"`
	Repos []overlayRepo `json:"repos"`
}

type overlayRepo struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// FetchPullRequests brings each picked pull request's head into its repo and
// returns the overlay of their branches, named after the first. A fork's is
// fetched into pr/<number>, which is for looking at: nothing pushes to forks.
// Any other is the repo's own branch, so the repo is fetched to bring it up to
// date with origin.
func (s *Service) FetchPullRequests(ctx context.Context, picked []PickedPullRequest) (OverlaySource, error) {
	open, err := s.PullRequests(ctx)
	if err != nil {
		return OverlaySource{}, err
	}
	pulls, err := pick(picked, open)
	if err != nil {
		return OverlaySource{}, err
	}
	jobs := make([]pluginsdk.Job, len(pulls))
	source := OverlaySource{Repos: make([]overlayRepo, len(pulls))}
	for i, pr := range pulls {
		method, args := "repos.fetch", map[string]any{"repo": pr.Repo}
		if pr.Fork {
			method, args["number"] = "repos.fetchPullRequest", pr.Number
		}
		if jobs[i], err = s.start(ctx, method, args); err != nil {
			return OverlaySource{}, err
		}
		source.Repos[i] = overlayRepo{Repo: pr.Repo, Branch: pr.LocalBranch}
	}
	for i, job := range jobs {
		if err := s.wait(ctx, job); err != nil {
			return OverlaySource{}, err
		}
		if !pulls[i].Fork {
			if err := s.checkReviewBranch(ctx, pulls[i]); err != nil {
				return OverlaySource{}, err
			}
		}
	}
	source.Name = source.Repos[0].Branch
	return source, nil
}

// A normal fetch updates the remote-tracking ref. Overlay creation prefers
// an existing local branch, which may still point at unrelated work.
func (s *Service) checkReviewBranch(ctx context.Context, pr selectedPull) error {
	var branches []struct {
		Name   string `json:"name"`
		Remote bool   `json:"remote"`
	}
	if err := s.core.Call(ctx, "repos.branches", &branches, map[string]any{"repo": pr.Repo}); err != nil {
		return err
	}
	for _, branch := range branches {
		if branch.Name != pr.LocalBranch {
			continue
		}
		if branch.Remote {
			return nil
		}
		local := "refs/heads/" + branch.Name
		remote := "refs/remotes/origin/" + branch.Name
		for _, refs := range [][2]string{{local, remote}, {remote, local}} {
			n, err := s.behind(ctx, pr.Repo, refs[0], refs[1])
			if err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("the local branch %s in %s differs from the pull request. Update it or rename it before reviewing", branch.Name, pr.Repo)
			}
		}
		return nil
	}
	return fmt.Errorf("origin no longer has the branch %s in %s", pr.LocalBranch, pr.Repo)
}

type selectedPull struct {
	Repo string
	PullRequest
}

// pick finds each picked pull request among the open ones. An overlay has one
// branch per repo, so it refuses two of one repo.
func pick(picked []PickedPullRequest, open []RepoPullRequests) ([]selectedPull, error) {
	if len(picked) == 0 {
		return nil, errors.New("pick a pull request")
	}
	out := make([]selectedPull, len(picked))
	for i, p := range picked {
		if slices.ContainsFunc(picked[:i], func(q PickedPullRequest) bool { return q.Repo == p.Repo }) {
			return nil, fmt.Errorf("an overlay has one branch per repo, so pick one pull request of %s", p.Repo)
		}
		r := slices.IndexFunc(open, func(r RepoPullRequests) bool { return r.Repo == p.Repo })
		n := -1
		if r >= 0 {
			if open[r].Error != "" {
				return nil, fmt.Errorf("cannot check pull request #%d in %s: %s", p.Number, p.Repo, open[r].Error)
			}
			n = slices.IndexFunc(open[r].PullRequests, func(pr PullRequest) bool { return pr.Number == p.Number })
		}
		if n < 0 {
			return nil, fmt.Errorf("%s has no open pull request #%d", p.Repo, p.Number)
		}
		out[i] = selectedPull{Repo: p.Repo, PullRequest: open[r].PullRequests[n]}
	}
	return out, nil
}
