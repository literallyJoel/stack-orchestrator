package main

import (
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func daysAgo(n int) int64 { return time.Now().Add(-time.Duration(n) * 24 * time.Hour).Unix() }

// hygieneCore plays a workspace of one repo, api, with the given branches.
func hygieneCore(repoState map[string]any, branches []map[string]any) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"repos.overview":     reply([]map[string]any{repoState}),
		"repos.branches":     reply(branches),
		"repos.commitPushed": reply(map[string]bool{"pushed": true}),
	}}
}

var defaultBranch = map[string]any{"name": "main", "snapshot": true}

var _ = ginkgo.Describe("Repository cleanup", func() {
	ginkgo.It("offers merged and upstream-deleted branches while protecting guarded branches", func(ctx ginkgo.SpecContext) {
		core := hygieneCore(map[string]any{"name": "api"}, []map[string]any{
			defaultBranch,
			{"name": "merged", "merged": true, "updated": 5},
			{"name": "gone", "merged": true, "upstreamGone": true},
			{"name": "current", "merged": true, "checkedOutIn": []any{map[string]any{"path": "/w/api", "main": true}}},
			{"name": "in-overlay", "upstreamGone": true, "checkedOutIn": []any{map[string]any{"path": "/w/.worktrees/ov/api", "overlay": "ov"}}},
			{"name": "origin-only", "remote": true, "merged": true},
			{"name": "in-progress", "ahead": 2},
		})
		s := &Service{core: core, forge: newGitHub()}

		h, err := s.Hygiene(ctx)
		Expect(err).NotTo(HaveOccurred())
		var offered []string
		for _, b := range h.Branches {
			offered = append(offered, b.Branch)
		}
		if want := []string{"merged", "gone"}; !reflect.DeepEqual(offered, want) {
			ginkgo.Fail(fmt.Sprintf("offered %v, want %v", offered, want))
		}
		Expect(h.Branches[1].UpstreamGone).To(BeTrue())
		Expect(h.Branches[0].UpstreamGone).To(BeFalse())
		Expect(h.Branches[0].Updated).To(BeNumerically("==", 5))
	})

	ginkgo.It("flags branches with local-only commits", func(ctx ginkgo.SpecContext) {
		core := hygieneCore(map[string]any{"name": "api"}, []map[string]any{
			{"name": "squashed", "tip": "111aaa", "upstreamGone": true},
			{"name": "pushed", "tip": "abc123", "upstreamGone": true},
			{"name": "unreadable", "upstreamGone": true},
			{"name": "merged", "tip": "222bbb", "merged": true},
		})
		core.handlers["repos.commitPushed"] = func(args []any) (any, error) {
			switch object(args)["commit"] {
			case "abc123":
				return map[string]bool{"pushed": true}, nil
			case "111aaa", "222bbb":
				return map[string]bool{"pushed": false}, nil
			}
			return nil, errors.New("unknown revision")
		}
		s := &Service{core: core, forge: newGitHub()}

		h, err := s.Hygiene(ctx)
		Expect(err).NotTo(HaveOccurred())
		got := map[string]bool{}
		for _, b := range h.Branches {
			got[b.Branch] = b.Unpushed
		}
		if want := map[string]bool{"squashed": true, "pushed": false, "unreadable": true, "merged": true}; !reflect.DeepEqual(got, want) {
			ginkgo.Fail(fmt.Sprintf("unpushed = %v, want %v", got, want))
		}
	})

	ginkgo.It("offers missing worktrees and old stashes", func(ctx ginkgo.SpecContext) {
		core := hygieneCore(map[string]any{
			"name": "api", "stashes": 2,
			"checkouts": []map[string]any{
				{"path": "/w/api", "main": true, "missing": true},
				{"path": "/w/.worktrees/ov/api", "overlay": "ov", "missing": true},
				{"path": "/w/.worktrees/kept/api"},
				{"path": "/drive/api", "missing": true, "locked": true},
			},
		}, nil)
		core.handlers["repos.stashes"] = reply([]map[string]any{
			{"hash": "new", "message": "wip", "time": daysAgo(3)},
			{"hash": "old", "message": "wip: login", "time": daysAgo(45)},
		})
		s := &Service{core: core, forge: newGitHub()}

		h, err := s.Hygiene(ctx)
		Expect(err).NotTo(HaveOccurred())
		if want := []StaleWorktree{{Repo: "api", Path: "/w/.worktrees/ov/api", Overlay: "ov"}}; !reflect.DeepEqual(h.Worktrees, want) {
			ginkgo.Fail(fmt.Sprintf("worktrees = %+v, want %+v", h.Worktrees, want))
		}
		Expect(h.Stashes).To(HaveLen(1))
		Expect(h.Stashes[0].Hash).To(Equal("old"))
	})

	ginkgo.It("retains results from readable repositories", func(ctx ginkgo.SpecContext) {
		core := &fakeCore{handlers: map[string]func([]any) (any, error){
			"repos.overview": reply([]map[string]any{{"name": "api"}, {"name": "broken", "error": "not a git repository"}, {"name": "web"}}),
			"repos.branches": func(args []any) (any, error) {
				if object(args)["repo"] == "web" {
					return nil, errors.New("git failed")
				}
				return []map[string]any{{"name": "merged", "merged": true}}, nil
			},
		}}
		s := &Service{core: core, forge: newGitHub()}

		h, err := s.Hygiene(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(h.Branches).To(HaveLen(1))
		Expect(h.Branches[0].Repo).To(Equal("api"))
		if want := []string{"broken: not a git repository", "web: git failed"}; !reflect.DeepEqual(h.Errors, want) {
			ginkgo.Fail(fmt.Sprintf("errors = %v, want %v", h.Errors, want))
		}
	})
})
