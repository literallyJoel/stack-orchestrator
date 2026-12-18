package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// github is the GitHub forge, over its REST API.
type github struct {
	api    string // https://api.github.com, or a test server
	client *http.Client

	mu sync.Mutex
	// limitedUntil is when GitHub's rate limit, once used up, resets; calls
	// before then fail without asking.
	limitedUntil time.Time
}

func newGitHub() *github {
	return &github{api: "https://api.github.com", client: &http.Client{Timeout: 20 * time.Second}}
}

// Repo reads owner/name from a remote URL, such as git@github.com:owner/name.git
// or https://github.com/owner/name.
func (*github) Repo(remote string) (string, bool) {
	var path string
	if rest, ok := strings.CutPrefix(remote, "git@github.com:"); ok {
		path = rest
	} else if u, err := url.Parse(remote); err == nil && u.Hostname() == "github.com" {
		path = u.Path
	} else {
		return "", false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if owner, name, ok := strings.Cut(path, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return path, true
}

func (*github) CompareURL(repo, base, head string) string {
	// Branch names keep their slashes, which GitHub reads as part of the name.
	ref := func(branch string) string { return strings.ReplaceAll(url.PathEscape(branch), "%2F", "/") }
	return "https://github.com/" + repo + "/compare/" + ref(base) + "..." + ref(head)
}

// ciLookups bounds how many pull requests' checks are read at once.
const ciLookups = 4

type githubPull struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	HTMLURL   string    `json:"html_url"`
	Draft     bool      `json:"draft"`
	UpdatedAt time.Time `json:"updated_at"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		Ref  string `json:"ref"`
		SHA  string `json:"sha"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"` // null once a fork is deleted
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// PullRequests reads the 100 most recently updated open pull requests, then
// each one's checks.
func (g *github) PullRequests(ctx context.Context, token, repo string) ([]PullRequest, error) {
	var pulls []githubPull
	if err := g.get(ctx, token, "/repos/"+repo+"/pulls?state=open&sort=updated&direction=desc&per_page=100", &pulls); err != nil {
		return nil, err
	}
	out := make([]PullRequest, len(pulls))
	var group errgroup.Group
	group.SetLimit(ciLookups)
	for i, p := range pulls {
		fork := p.Head.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, repo)
		out[i] = PullRequest{
			Number: p.Number, Title: p.Title, URL: p.HTMLURL, Author: p.User.Login, Draft: p.Draft,
			Branch: p.Head.Ref, Base: p.Base.Ref, Fork: fork, LocalBranch: p.Head.Ref, Updated: p.UpdatedAt,
		}
		if fork {
			out[i].LocalBranch = workspace.PullRequestBranch(p.Number)
		}
		group.Go(func() (err error) {
			out[i].CI, err = g.ci(ctx, token, repo, p.Head.SHA)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

type githubCheck struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	App        struct {
		ID int64 `json:"id"`
	} `json:"app"`
}

// GitHub can return a cancelled Actions run alongside its replacement on
// the same commit. A different check or another provider cannot replace it.
func (run githubCheck) supersededBy(other githubCheck) bool {
	return run.Name != "" && run.Name == other.Name && run.App.ID != 0 && run.App.ID == other.App.ID && other.ID > run.ID
}

// ci combines a commit's check runs, such as GitHub Actions', with its commit
// statuses, which older CI services set.
func (g *github) ci(ctx context.Context, token, repo, sha string) (string, error) {
	var runs struct {
		CheckRuns []githubCheck `json:"check_runs"`
	}
	var status struct {
		State      string `json:"state"`
		TotalCount int    `json:"total_count"`
	}
	commit := "/repos/" + repo + "/commits/" + sha
	if err := errors.Join(g.get(ctx, token, commit+"/check-runs?per_page=100", &runs), g.get(ctx, token, commit+"/status", &status)); err != nil {
		return "", err
	}
	var failed, pending, passed bool
	for _, run := range runs.CheckRuns {
		switch {
		case run.Status != "completed":
			pending = true
		case run.Conclusion == "cancelled" && slices.ContainsFunc(runs.CheckRuns, run.supersededBy):
			continue
		case slices.Contains([]string{"failure", "cancelled", "timed_out", "action_required", "startup_failure"}, run.Conclusion):
			failed = true
		default: // success, neutral or skipped
			passed = true
		}
	}
	// With no statuses GitHub still answers "pending".
	if status.TotalCount > 0 {
		switch status.State {
		case "failure", "error":
			failed = true
		case "pending":
			pending = true
		default:
			passed = true
		}
	}
	switch {
	case failed:
		return "failure", nil
	case pending:
		return "pending", nil
	case passed:
		return "success", nil
	}
	return "", nil
}

// get reads a GitHub API path into v.
func (g *github) get(ctx context.Context, token, path string, v any) error {
	return g.do(ctx, token, http.MethodGet, path, nil, v)
}

// do calls a GitHub API path, with body as JSON when it is not nil, and reads
// the answer into v.
func (g *github) do(ctx context.Context, token, method, path string, body, v any) error {
	g.mu.Lock()
	until := g.limitedUntil
	g.mu.Unlock()
	if time.Now().Before(until) {
		return rateLimited(until)
	}
	var sent io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.api+path, sent)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 == 2 {
		return json.NewDecoder(res.Body).Decode(v)
	}
	if until, ok := resetTime(res); ok {
		g.mu.Lock()
		g.limitedUntil = until
		g.mu.Unlock()
		return rateLimited(until)
	}
	var failure struct {
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.NewDecoder(res.Body).Decode(&failure)
	msg := failure.Message
	for _, e := range failure.Errors {
		msg += ": " + e.Message
	}
	if res.StatusCode == http.StatusNotFound && (msg == "" || msg == http.StatusText(res.StatusCode)) {
		return errors.New("GitHub returned 404. Check the repository and your access.")
	}
	return fmt.Errorf("GitHub answered %s: %s", res.Status, msg)
}

func (g *github) CreatePullRequest(ctx context.Context, token, repo string, pr NewPullRequest) (PullRequest, error) {
	var created githubPull
	err := g.do(ctx, token, http.MethodPost, "/repos/"+repo+"/pulls", map[string]any{
		"title": pr.Title, "body": pr.Body, "head": pr.Branch, "base": pr.Base, "draft": pr.Draft,
	}, &created)
	return PullRequest{
		Number: created.Number, Title: created.Title, URL: created.HTMLURL, Author: created.User.Login, Draft: created.Draft,
		Branch: pr.Branch, Base: pr.Base, LocalBranch: pr.Branch, Updated: time.Now(),
	}, err
}

// resetTime is when a rate limit GitHub answered with resets: the primary
// limit's X-RateLimit-Reset once none remain, or a secondary limit's
// Retry-After.
func resetTime(res *http.Response) (time.Time, bool) {
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusTooManyRequests {
		return time.Time{}, false
	}
	if seconds, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil {
		return time.Now().Add(time.Duration(seconds) * time.Second), true
	}
	if res.Header.Get("X-RateLimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			return time.Unix(reset, 0), true
		}
	}
	return time.Time{}, false
}

func rateLimited(until time.Time) error {
	return fmt.Errorf("GitHub's rate limit is used up until %s", until.Local().Format("15:04"))
}

func githubToken(ctx context.Context, setting string) (string, error) {
	if setting != "" {
		return setting, nil
	}
	out, err := sysenv.Command(ctx, "", nil, "gh", "auth", "token", "--hostname", "github.com").Output()
	if token := strings.TrimSpace(string(out)); err == nil && token != "" {
		return token, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// CLI output can contain credentials, even on failure.
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return "", errors.New("Couldn’t run the GitHub CLI (gh). Check its installation on the machine hosting this workspace or add a token in Git plugin settings.")
	}
	return "", errors.New("Sign in to github.com with the GitHub CLI on the machine hosting this workspace or add a token in Git plugin settings.")
}
