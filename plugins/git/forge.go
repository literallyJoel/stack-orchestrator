package main

import (
	"context"
	"time"
)

// A forge hosts repos and their pull requests. GitHub is the only one so far;
// another, such as GitLab, can follow by implementing this.
type forge interface {
	// Repo is the forge's name for the repo at a remote URL, such as
	// owner/name, and false for a remote elsewhere.
	Repo(remote string) (string, bool)
	// CompareURL is the forge's view of what head changes against base.
	CompareURL(repo, base, head string) string
	// PullRequests are the repo's open pull requests, with their CI status,
	// most recently updated first.
	PullRequests(ctx context.Context, token, repo string) ([]PullRequest, error)
	// CreatePullRequest opens a pull request from a branch of the repo.
	CreatePullRequest(ctx context.Context, token, repo string, pr NewPullRequest) (PullRequest, error)
}

// NewPullRequest is a pull request to open.
type NewPullRequest struct {
	Title string
	Body  string
	// Branch is the head branch, which must be on the forge, and Base the
	// branch it is to be merged into.
	Branch string
	Base   string
	Draft  bool
}

// PullRequest is an open pull request.
type PullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Author string `json:"author"`
	Draft  bool   `json:"draft"`
	// Branch is the head branch, on another repo when Fork is set.
	Branch string `json:"branch"`
	Base   string `json:"base"`
	Fork   bool   `json:"fork"`
	// LocalBranch is the branch an overlay checks it out on: Branch, or for a
	// fork's, the pr/<number> branch repos.fetchPullRequest fetches it into.
	LocalBranch string `json:"localBranch"`
	// CI is the head commit's checks together: "success", "failure",
	// "pending", or "" when it has none.
	CI      string    `json:"ci"`
	Updated time.Time `json:"updated"`
}
