package main

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type changingForge struct {
	github
	number int
}

func (f *changingForge) PullRequests(_ context.Context, _ string, repo string) ([]PullRequest, error) {
	return []PullRequest{{Number: f.number, Title: repo}}, nil
}

type blockedForge struct {
	github
	calls   atomic.Int32
	holdAll bool
	release chan struct{}
}

func (f *blockedForge) PullRequests(ctx context.Context, token, _ string) ([]PullRequest, error) {
	n := f.calls.Add(1)
	if n == 1 || f.holdAll {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.release:
		}
	}
	return []PullRequest{{Number: int(n), Author: token}}, nil
}

func describeService(suite *testing.T) {
	ginkgo.Describe("Pull request service", func() {
		ginkgo.It("rejects stale or divergent local branches for review", func(ctx ginkgo.SpecContext) {
			for _, tc := range []struct {
				local, remote int
			}{{0, 1}, {1, 0}, {1, 1}, {0, 0}} {
				core := &fakeCore{handlers: map[string]func([]any) (any, error){
					"repos.branches": reply([]map[string]string{{"name": "review"}}),
					"repos.compare": func(args []any) (any, error) {
						count := map[string]int{"refs/heads/review": tc.local, "refs/remotes/origin/review": tc.remote}
						return map[string]int{"totalCommits": count[object(args)["head"].(string)]}, nil
					},
				}}
				err := (&Service{core: core}).checkReviewBranch(ctx, selectedPull{Repo: "api", PullRequest: PullRequest{LocalBranch: "review"}})
				if (err == nil) != (tc.local == 0 && tc.remote == 0) {
					ginkgo.Fail(fmt.Sprintf("branch differences %+v: %v", tc, err))
				}
			}
		})

		ginkgo.It("matches selected pull requests to their local branches", func() {
			open := []RepoPullRequests{
				{Repo: "api", PullRequests: []PullRequest{{Number: 3, LocalBranch: "feat/login"}, {Number: 4, LocalBranch: "fix"}}},
				{Repo: "web", PullRequests: []PullRequest{{Number: 9, Fork: true, LocalBranch: "pr/9"}}},
				{Repo: "infra", Error: "GitHub returned 404"},
			}
			got, err := pick([]PickedPullRequest{{Repo: "web", Number: 9}, {Repo: "api", Number: 3}}, open)
			Expect(err).NotTo(HaveOccurred())
			if branches := []string{got[0].LocalBranch, got[1].LocalBranch}; !slices.Equal(branches, []string{"pr/9", "feat/login"}) {
				ginkgo.Fail(fmt.Sprintf("got %v", branches))
			}

			for _, tc := range []struct {
				name   string
				picked []PickedPullRequest
				want   string
			}{
				{"none", nil, "pick a pull request"},
				{"two of a repo", []PickedPullRequest{{"api", 3}, {"api", 4}}, "an overlay has one branch per repo, so pick one pull request of api"},
				{"closed since", []PickedPullRequest{{"api", 5}}, "api has no open pull request #5"},
				{"lost access", []PickedPullRequest{{"infra", 2}}, "cannot check pull request #2 in infra: GitHub returned 404"},
				{"repo not on the forge", []PickedPullRequest{{"docs", 1}}, "docs has no open pull request #1"},
			} {
				if _, err := pick(tc.picked, open); err == nil || err.Error() != tc.want {
					ginkgo.Fail(fmt.Sprintf("%s: got %v, want %q", tc.name, err, tc.want))
				}
			}
		})

		ginkgo.It("caches results for one minute per repository and account", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				core := &fakeCore{handlers: map[string]func([]any) (any, error){
					"repos.overview": reply([]repo{
						{Name: "api", Origin: "git@github.com:acme/api.git"},
						{Name: "web", Origin: "git@github.com:acme/web.git"},
					}),
				}}
				config := settings{GitHubToken: "first"}
				f := &changingForge{number: 1}
				s := &Service{core: core, forge: f, settings: func() (settings, error) { return config, nil }}
				read := func(want int) []PullRequest {
					t.Helper()
					got, err := s.PullRequests(t.Context())
					Expect(err).NotTo(HaveOccurred())
					Expect(got).To(HaveLen(2))
					for _, r := range got {
						Expect(r.PullRequests).To(HaveLen(1))
						Expect(r.PullRequests[0].Title).To(Equal("acme/" + r.Repo))
						Expect(r.PullRequests[0].Number).To(Equal(want))
					}
					return got[0].PullRequests
				}

				read(1)
				f.number = 2
				read(1)
				config.GitHubToken = "second"
				// Both a fresh answer and a cache hit belong to the caller.
				read(2)[0].Number = 99
				read(2)[0].Number = 98
				read(2)
				f.number = 3
				time.Sleep(time.Minute)
				read(3)
			})
		})

		ginkgo.It("shares overlapping reads", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				var cache pullCache
				f := &blockedForge{holdAll: true, release: make(chan struct{})}
				const readers = 8
				results := make(chan []PullRequest, readers)
				for range readers {
					go func() {
						defer ginkgo.GinkgoRecover()

						pulls, err := cache.list(t.Context(), f, "first", "acme/api")
						Expect(err).NotTo(HaveOccurred())
						results <- pulls
					}()
				}
				synctest.Wait()
				Expect(f.calls.Load()).To(BeNumerically("==", 1))
				ctx, cancel := context.WithCancel(t.Context())
				stopped := make(chan error, 1)
				go func() { _, err := cache.list(ctx, f, "first", "acme/api"); stopped <- err }()
				synctest.Wait()
				cancel()
				Expect(<-stopped).To(Equal(context.Canceled))
				close(f.release)
				Expect(f.calls.Load()).To(BeNumerically("==", 1), "the cancelled reader made another forge call")
				for range readers {
					got := <-results
					Expect(got).To(HaveLen(1))
					Expect(got[0].Number).To(BeNumerically("==", 1))
					got[0].Number = 99
				}
			})
		})

		ginkgo.Context("discards detached reads", func() {
			for _, action := range []string{"cancel", "invalidate", "switch account"} {
				ginkgo.It(action, func() {
					synctest.Test(suite, func(t *testing.T) {
						defer ginkgo.GinkgoRecover()
						var cache pullCache
						f := &blockedForge{release: make(chan struct{})}
						ctx, cancel := context.WithCancel(t.Context())
						defer cancel()
						done := make(chan error, 1)
						go func() { _, err := cache.list(ctx, f, "first", "acme/api"); done <- err }()
						synctest.Wait()
						token := "first"
						switch action {
						case "invalidate":
							cache.invalidate("acme/api")
						case "switch account":
							token = "second"
						}
						read := func() {
							got, err := cache.list(t.Context(), f, token, "acme/api")
							Expect(err).NotTo(HaveOccurred())
							Expect(got).To(HaveLen(1))
							Expect(got[0].Number).To(BeNumerically("==", 2))
							Expect(got[0].Author).To(Equal(token))
						}
						go read()
						synctest.Wait()
						if action == "cancel" {
							cancel()
						} else {
							Expect(f.calls.Load()).To(BeNumerically("==", 2), "new request waited on an obsolete read")
							close(f.release)
						}
						if err := <-done; (action == "cancel") != (err == context.Canceled) {
							ginkgo.Fail(fmt.Sprintf("first read: %v", err))
						}
						synctest.Wait()
						read()
						Expect(f.calls.Load()).To(BeNumerically("==", 2))
					})
				})
			}
		})
	})
}
