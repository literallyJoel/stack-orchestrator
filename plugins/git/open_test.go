package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// openingForge records the pull request it is asked to open.
type openingForge struct {
	github
	token, repo string
	opened      []NewPullRequest
}

func (f *openingForge) PullRequests(_ context.Context, _ string, repo string) ([]PullRequest, error) {
	if repo == "acme/api" && len(f.opened) > 0 {
		return []PullRequest{{Number: 31}}, nil
	}
	return []PullRequest{}, nil
}

func (f *openingForge) CreatePullRequest(_ context.Context, token, repo string, pr NewPullRequest) (PullRequest, error) {
	f.token, f.repo = token, repo
	f.opened = append(f.opened, pr)
	return PullRequest{Number: 31, URL: "https://github.com/acme/api/pull/31"}, nil
}

func openingCore(commits []string, pushed ...string) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"repos.overview": reply([]repo{
			{Name: "api", DefaultBranch: "main", Origin: "git@github.com:acme/api.git"},
			{Name: "notes", DefaultBranch: "main"},
		}),
		"repos.compare": func(args []any) (any, error) {
			refs := commits
			if object(args)["head"] == "refs/remotes/origin/feat" {
				refs = pushed
			}
			hashes := make([]map[string]string, len(refs))
			for i, c := range refs {
				hashes[i] = map[string]string{"hash": c}
			}
			return map[string]any{"commits": hashes, "totalCommits": len(hashes)}, nil
		},
	}}
}

var _ = ginkgo.Describe("Opening pull requests", func() {
	ginkgo.It("targets the default branch from a pushed branch", func(ctx ginkgo.SpecContext) {
		f := &openingForge{}
		s := &Service{
			core: openingCore([]string{"c2", "c1"}, "c2"), forge: f,
			settings: func() (settings, error) { return settings{GitHubToken: "tok"}, nil },
		}
		if pulls, err := s.PullRequests(ctx); err != nil || len(pulls) != 1 || len(pulls[0].PullRequests) != 0 {
			ginkgo.Fail(fmt.Sprintf("initial pulls: %+v, %v", pulls, err))
		}
		pr, err := s.OpenPullRequest(ctx, NewPullRequestOf{Repo: "api", Title: "Add login", Body: "Why", Branch: "feat", Draft: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(pr.Number).To(BeNumerically("==", 31))
		Expect(f.token).To(Equal("tok"))
		Expect(f.repo).To(Equal("acme/api"))
		Expect(f.opened).To(HaveLen(1))
		Expect(f.opened[0]).To(Equal((NewPullRequest{Title: "Add login", Body: "Why", Branch: "feat", Base: "main", Draft: true})))
		if pulls, err := s.PullRequests(ctx); err != nil || len(pulls) != 1 || len(pulls[0].PullRequests) != 1 || pulls[0].PullRequests[0].Number != 31 {
			ginkgo.Fail(fmt.Sprintf("new pull request missing from listing: %+v, %v", pulls, err))
		}
	})

	ginkgo.It("opens nothing when prerequisites fail", func(ctx ginkgo.SpecContext) {
		for _, tc := range []struct {
			name, want string
			core       *fakeCore
			in         NewPullRequestOf
		}{
			{"no title", "needs a title", openingCore([]string{"c1"}, "c1"), NewPullRequestOf{Repo: "api", Title: " ", Branch: "feat"}},
			{"not on GitHub", "no origin on GitHub", openingCore([]string{"c1"}, "c1"), NewPullRequestOf{Repo: "notes", Title: "T", Branch: "feat"}},
			{"nothing beyond the base", "no commits beyond main", openingCore(nil), NewPullRequestOf{Repo: "api", Title: "T", Branch: "feat"}},
			{"origin advanced beyond the local branch", "differs from origin", openingCore([]string{"c1"}, "c2", "c1"), NewPullRequestOf{Repo: "api", Title: "T", Branch: "feat"}},
			{"not pushed", "push it first", openingCore([]string{"c2", "c1"}, "c1"), NewPullRequestOf{Repo: "api", Title: "T", Branch: "feat"}},
		} {
			f := &openingForge{}
			s := &Service{core: tc.core, forge: f, settings: func() (settings, error) { return settings{GitHubToken: "tok"}, nil }}
			if _, err := s.OpenPullRequest(ctx, tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
				ginkgo.Fail(fmt.Sprintf("%s: got %v, want it to say %q", tc.name, err, tc.want))
			}
			Expect(f.opened).To(BeEmpty())
		}
	})

	ginkgo.It("checks commits against the selected base", func(ctx ginkgo.SpecContext) {
		core := openingCore([]string{"c1"}, "c1")
		core.handlers["repos.compare"] = func(args []any) (any, error) {
			Expect(object(args)["base"]).To(Equal("release"))
			return map[string]any{"commits": []map[string]string{}, "totalCommits": 0}, nil
		}
		f := &openingForge{}
		s := &Service{core: core, forge: f}
		_, err := s.OpenPullRequest(ctx, NewPullRequestOf{Title: "T", Repo: "api", Branch: "feat", Base: "release"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("no commits beyond release"))
		Expect(len(f.opened)).To(BeNumerically("<=", 0))
	})
})
