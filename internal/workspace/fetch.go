package workspace

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

const (
	// fetchTimeout bounds one repo's fetch, so a stalled remote cannot hold the job.
	fetchTimeout     = 90 * time.Second
	fetchConcurrency = 2
	// autoFetchBackoff is how long automatic fetches leave a repo alone after
	// its fetch failed. Fetch all, started by hand, always tries again.
	autoFetchBackoff = time.Hour
)

var fetchArgs = []string{"fetch", "--prune", "origin"}

type Fetcher struct {
	mu       sync.Mutex
	failedAt map[string]time.Time
}

func (f *Fetcher) recentlyFailed(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.failedAt[path]
	return ok && time.Since(at) < autoFetchBackoff
}

func (f *Fetcher) record(path string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.failedAt, path)
		return
	}
	if f.failedAt == nil {
		f.failedAt = make(map[string]time.Time)
	}
	f.failedAt[path] = time.Now()
}

// FetchAll fetches origin for each repo, as a job. Up to fetchConcurrency repos
// fetch at once, each bounded by fetchTimeout, and prompts are disabled. When
// auto is set, repos whose fetch failed recently are skipped, so a repo that
// needs a credential does not get retried on every visit. A repo with no origin
// is skipped. The rest still run when one fails.
func (f *Fetcher) FetchAll(repos []Repo, auto bool) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		var work []Repo
		for _, r := range repos {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !HasOrigin(ctx, r.Path) {
				log(fmt.Sprintf("== %s: no origin remote, nothing to fetch", r.Name))
				continue
			}
			if auto && f.recentlyFailed(r.Path) {
				log(fmt.Sprintf("== %s: skipped, its last fetch failed; use Fetch all to retry", r.Name))
				continue
			}
			work = append(work, r)
		}

		type result struct {
			out string
			err error
		}
		results := make([]result, len(work))
		inParallel(len(work), fetchConcurrency, func(i int) {
			fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
			defer cancel()
			out, err := Git(fctx, work[i].Path, fetchArgs...)
			results[i] = result{out, err}
			if ctx.Err() == nil {
				f.record(work[i].Path, err)
			}
		})
		if err := ctx.Err(); err != nil {
			return err
		}

		var failures []string
		for i, w := range work {
			log("== " + w.Name)
			jobs.LogLines(results[i].out, log)
			if results[i].err != nil {
				failures = append(failures, w.Name)
				log("error: " + results[i].err.Error())
			}
		}
		if len(failures) > 0 {
			return fmt.Errorf("could not fetch: %s", strings.Join(failures, ", "))
		}
		return nil
	}
}

// FetchOrigin updates origin's branches and drops any that were deleted there.
func (f *Fetcher) FetchOrigin(repoPath string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		err := GitJob(repoPath, fetchArgs...)(ctx, log)
		if ctx.Err() == nil {
			f.record(repoPath, err)
		}
		return err
	}
}

func lastFetch(ctx context.Context, path string) int64 {
	file, err := Git(ctx, path, "rev-parse", "--path-format=absolute", "--git-path", "FETCH_HEAD")
	if err != nil {
		return 0
	}
	info, err := os.Stat(strings.TrimSuffix(file, "\n"))
	if err != nil {
		return 0
	}
	return info.ModTime().Unix()
}

// HasOrigin reports whether the repo has an origin remote, the only one that is
// fetched. A repo without one has nothing to fetch, so "behind" can't be known.
func HasOrigin(ctx context.Context, path string) bool {
	out, err := Git(ctx, path, "remote")
	if err != nil {
		return false
	}
	for _, name := range strings.Split(out, "\n") {
		if strings.TrimSpace(name) == "origin" {
			return true
		}
	}
	return false
}

// OriginURL omits credentials and query tokens from shared remotes. SSH
// needs the login name, as in both ssh://git@host/repo and git@host:repo.
func OriginURL(ctx context.Context, path string) string {
	out, err := Git(ctx, path, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	raw := strings.TrimSpace(out)
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ""
	}
	u.RawQuery, u.ForceQuery, u.Fragment = "", false, ""
	switch u.Scheme {
	case "ssh", "git+ssh", "ssh+git":
		if u.User != nil {
			u.User = url.User(u.User.Username())
		}
	default:
		u.User = nil
	}
	return u.String()
}
