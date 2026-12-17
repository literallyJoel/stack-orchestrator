package workspace

import (
	"context"
	"strconv"
	"strings"
	"sync"
)

type RepoStatus struct {
	Name string `json:"name"`
	Path string `json:"path"`
	CheckoutState
	Preview   *CheckoutPreview `json:"preview,omitempty"`
	Worktrees []Worktree       `json:"worktrees"`
	// HasRemote is true when the repo has an origin to fetch from.
	HasRemote bool `json:"hasRemote"`
	// FetchedAt is when origin was last fetched, in Unix seconds, or 0 when it
	// never has been. Behind counts are only as current as this.
	FetchedAt int64  `json:"fetchedAt"`
	Error     string `json:"error,omitempty"`
}

func Inspect(ctx context.Context, repo Repo) RepoStatus {
	st := InspectCheckout(ctx, repo)
	st.FetchedAt = lastFetch(ctx, repo.Path)
	if st.Error == "" {
		st.HasRemote = HasOrigin(ctx, repo.Path)
	}
	return st
}

// InspectCheckout reads just the working tree and branch status. Use Inspect
// when the caller also needs the origin and the last fetch time.
func InspectCheckout(ctx context.Context, repo Repo) RepoStatus {
	st := RepoStatus{Name: repo.Name, Path: repo.Path, Worktrees: []Worktree{}}
	state, err := readCheckoutState(ctx, repo.Path)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.CheckoutState = state
	return st
}

// CheckoutState is what `git status` says about one checkout.
type CheckoutState struct {
	// Branch is the branch checked out, or "" when HEAD is detached.
	Branch string `json:"branch"`
	// Upstream is the tracking branch, or "" if none is configured.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	// Conflicted counts unmerged paths, which a merge or rebase left for the user.
	Conflicted int `json:"conflicted"`
	Changed    int `json:"changed"`
	// UpstreamGone is true when the branch tracks an upstream that was deleted
	// on origin, which usually happens when its pull request is merged.
	UpstreamGone bool `json:"upstreamGone"`
}

func readCheckoutState(ctx context.Context, path string) (CheckoutState, error) {
	out, err := Git(ctx, path, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return CheckoutState{}, err
	}
	var st CheckoutState
	var counted bool
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			if head := strings.TrimPrefix(line, "# branch.head "); head != "(detached)" {
				st.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			// Git leaves the counts out when the upstream no longer exists.
			counted = true
			parts := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(parts) == 2 {
				st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(parts[0], "+"))
				st.Behind, _ = strconv.Atoi(strings.TrimPrefix(parts[1], "-"))
			}
		case strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "u "):
			st.Conflicted++
			st.Changed++
		default:
			st.Changed++
		}
	}
	st.UpstreamGone = st.Upstream != "" && !counted
	return st, nil
}

// InspectAll inspects repos concurrently and returns results in input order.
func InspectAll(ctx context.Context, repos []Repo) []RepoStatus {
	out := make([]RepoStatus, len(repos))
	ReadRepos(len(repos), func(i int) { out[i] = Inspect(ctx, repos[i]) })
	return out
}

// ReadRepos runs one read per repo, with a bounded number of Git processes.
// Each call to read owns its result at index i.
func ReadRepos(n int, read func(i int)) {
	inParallel(n, gitConcurrency, read)
}

// gitConcurrency bounds the git commands one read runs at once, so a large
// workspace does not start a process per repo.
const gitConcurrency = 4

// inParallel calls fn for 0 to n-1, at most limit at a time, and returns when
// every call has.
func inParallel(n, limit int, fn func(i int)) {
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range n {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			fn(i)
		})
	}
	wg.Wait()
}

type changes struct {
	modified, untracked []string
	conflicted          bool
	porcelain           string
}

func readChanges(ctx context.Context, path string) (changes, error) {
	out, err := Git(ctx, path, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return changes{}, err
	}
	result := changes{modified: []string{}, untracked: []string{}, porcelain: out}
	for fields := strings.Split(out, "\x00"); len(fields) > 0; fields = fields[1:] {
		entry := fields[0]
		if len(entry) < 4 {
			continue
		}
		code, name := entry[:2], entry[3:]
		if code == "??" {
			result.untracked = append(result.untracked, name)
			continue
		}
		result.modified = append(result.modified, name)
		if strings.ContainsAny(code, "RC") && len(fields) > 1 {
			fields = fields[1:] // porcelain -z also reports the previous path
		}
		if strings.ContainsRune(code, 'U') || code == "DD" || code == "AA" {
			result.conflicted = true
		}
	}
	return result, nil
}
