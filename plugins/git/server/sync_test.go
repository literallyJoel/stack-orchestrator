package main

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// overlayCore plays a core where the overlay ov has branches in api and web.
func overlayCore() *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"overlays.list": reply([]map[string]any{
			{"id": "ov", "repos": []map[string]string{{"repo": "api", "branch": "feat"}, {"repo": "web", "branch": "feat"}}},
		}),
	}}
}

// succeeded is the answer of a core method that starts a job that has ended.
var succeeded = reply(map[string]any{"job": map[string]any{"id": "j", "status": "succeeded"}})

var _ = ginkgo.Describe("Overlay synchronisation", func() {
	ginkgo.It("previews divergence and conflicts for every repository", func(ctx ginkgo.SpecContext) {
		core := overlayCore()
		core.handlers["repos.checkMerge"] = func(args []any) (any, error) {
			if object(args)["repo"] == "web" {
				return map[string]any{"base": "origin/main", "clean": false, "conflicts": []string{"README"}}, nil
			}
			return map[string]any{"base": "origin/main", "clean": true, "conflicts": []string{}}, nil
		}
		core.handlers["repos.compare"] = func(args []any) (any, error) {
			return map[string]any{"totalCommits": map[string]int{"api": 3, "web": 1}[object(args)["repo"].(string)]}, nil
		}
		s := &Service{core: core, settings: func() (settings, error) { return settings{SyncStrategy: "merge"}, nil }}

		got, err := s.SyncPreview(ctx, "ov")
		Expect(err).NotTo(HaveOccurred())
		want := SyncPreview{Strategy: "merge", Repos: []RepoSync{
			{Repo: "api", Branch: "feat", Base: "origin/main", Behind: 3, Clean: true, Conflicts: []string{}},
			{Repo: "web", Branch: "feat", Base: "origin/main", Behind: 1, Conflicts: []string{"README"}},
		}}
		Expect(got).To(Equal(want))
		// The commits the base has that the branch lacks: base is the head, the branch the base.
		if c := object(core.called("repos.compare")[0]); c["head"] != "origin/main" || c["base"] != "feat" {
			ginkgo.Fail(fmt.Sprintf("compared %v", c))
		}
	})

	ginkgo.It("rebases unless overridden by settings or the caller", func(ctx ginkgo.SpecContext) {
		for _, tc := range []struct{ name, setting, strategy, want string }{
			{"default", "", "", "rebase"},
			{"setting", "merge", "", "merge"},
			{"asked for", "merge", "rebase", "rebase"},
		} {
			core := overlayCore()
			core.handlers["overlays.sync"] = succeeded
			s := &Service{core: core, settings: func() (settings, error) { return settings{SyncStrategy: tc.setting}, nil }}
			if _, err := s.SyncOverlay(ctx, "ov", tc.strategy); err != nil {
				ginkgo.Fail(fmt.Sprintf("%s: %v", tc.name, err))
			}
			if got := object(core.called("overlays.sync")[0]); got["strategy"] != tc.want || got["id"] != "ov" {
				ginkgo.Fail(fmt.Sprintf("%s: asked the core for %v, want %s", tc.name, got, tc.want))
			}
		}

		s := &Service{core: overlayCore(), settings: func() (settings, error) { return settings{}, nil }}
		Expect(s.SyncOverlay(ctx, "ov", "squash")).Error().To(HaveOccurred(), "an unknown strategy should be refused")
	})

	ginkgo.It("pushes nothing after a conflict refusal", func(ctx ginkgo.SpecContext) {
		core := overlayCore()
		core.handlers["overlays.sync"] = func([]any) (any, error) { return nil, errors.New("web would conflict: README") }
		s := &Service{core: core, settings: func() (settings, error) { return settings{}, nil }}

		if _, err := s.SyncOverlay(ctx, "ov", ""); err == nil || err.Error() != "web would conflict: README" {
			ginkgo.Fail(fmt.Sprintf("got %v, want the core's refusal", err))
		}
		Expect(core.called("repos.push")).To(BeEmpty())
		Expect(core.called("overlays.unpushed")).To(BeEmpty())
	})

	ginkgo.It("checks all reviewed branches before publishing", func(ctx ginkgo.SpecContext) {
		core := overlayCore()
		core.handlers["overlays.unpushed"] = reply(map[string]any{"repos": []UnpushedRepo{
			{Repo: "api", Branch: "feat", Tip: "one", Ahead: 1},
			{Repo: "web", Branch: "feat", Tip: "two", Ahead: 1, Unpushed: 1},
		}})
		core.handlers["repos.push"] = succeeded
		s := &Service{core: core}
		api := PushTarget{"api", "feat", "one"}
		web := PushTarget{"web", "feat", "two"}
		for _, reviewed := range [][]PushTarget{nil, {api}, {api, {"web", "feat", "old"}}, {api, {"web", "other", "two"}}} {
			if _, err := s.PushReviewed(ctx, "ov", reviewed, true); err == nil || len(core.called("repos.push")) != 0 {
				ginkgo.Fail(fmt.Sprintf("allowed stale review %+v: %v", reviewed, err))
			}
		}

		pushed, err := s.PushReviewed(ctx, "ov", []PushTarget{api, web}, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(pushed).To(Equal([]string{"api", "web"}))
		for i, target := range []PushTarget{api, web} {
			args := object(core.called("repos.push")[i])
			Expect(args["repo"]).To(Equal(target.Repo))
			Expect(args["expectedTip"]).To(Equal(target.Tip))
			Expect(args["forceWithLease"]).To(BeFalse())
		}
	})

	ginkgo.It("rejects mismatched worktrees before pushing", func(ctx ginkgo.SpecContext) {
		for _, branch := range []string{"other", ""} {
			core := overlayCore()
			core.handlers["overlays.unpushed"] = reply(map[string]any{"repos": []UnpushedRepo{
				{Repo: "api", Branch: "feat", Unpushed: 1},
				{Repo: "web", Branch: branch, Unpushed: 2},
			}})
			s := &Service{core: core}
			if _, err := s.PushOverlay(ctx, "ov", true); err == nil || len(core.called("repos.push")) != 0 {
				ginkgo.Fail(fmt.Sprintf("push with web on %q should have stopped before pushing api: %v", branch, err))
			}
		}
	})

	ginkgo.It("pushes only missing branches and stops on failure", func(ctx ginkgo.SpecContext) {
		core := overlayCore()
		core.handlers["overlays.list"] = reply([]overlayInfo{{ID: "ov", Repos: []overlayRepo{
			{"api", "feat"}, {"docs", "feat"}, {"web", "feat"}, {"infra", "feat"},
		}}})
		core.handlers["overlays.unpushed"] = reply(map[string]any{"overlay": "ov", "repos": []UnpushedRepo{
			{Repo: "api", Branch: "feat", Unpushed: 2},
			{Repo: "docs", Branch: "feat", Unpushed: 0},
			{Repo: "web", Branch: "feat", Unpushed: 1},
			{Repo: "infra", Branch: "feat", Unpushed: 1},
		}})
		core.handlers["repos.push"] = func(args []any) (any, error) {
			if object(args)["repo"] == "web" {
				return nil, errors.New("rejected: origin has commits this repo never had")
			}
			return succeeded(args)
		}
		s := &Service{core: core}

		_, err := s.PushOverlay(ctx, "ov", true)
		if want := "Already pushed api. Stopped at web. rejected: origin has commits this repo never had"; err == nil || err.Error() != want {
			ginkgo.Fail(fmt.Sprintf("got %v, want %q", err, want))
		}
		var pushed []string
		for _, args := range core.called("repos.push") {
			pushed = append(pushed, object(args)["repo"].(string))
			Expect(object(args)["forceWithLease"]).To(BeTrue())
			Expect(object(args)["branch"]).To(Equal("feat"))
		}
		if want := []string{"api", "web"}; !reflect.DeepEqual(pushed, want) {
			ginkgo.Fail(fmt.Sprintf("pushed %v, want %v: docs has nothing to push, and infra comes after the failure", pushed, want))
		}
	})

	ginkgo.It("waits for each push and reports published branches", func(ctx ginkgo.SpecContext) {
		core := overlayCore()
		core.handlers["overlays.unpushed"] = reply(map[string]any{"repos": []UnpushedRepo{{Repo: "api", Branch: "feat", Unpushed: 1}}})
		core.handlers["repos.push"] = reply(map[string]any{"job": map[string]any{"id": "p1", "status": "running"}})
		core.handlers["jobs.wait"] = reply(map[string]any{"job": map[string]any{"id": "p1", "status": "succeeded"}})
		s := &Service{core: core}

		pushed, err := s.PushOverlay(ctx, "ov", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(pushed).To(Equal([]string{"api"}))
		if got := object(core.called("repos.push")[0]); got["forceWithLease"] != false {
			ginkgo.Fail(fmt.Sprintf("a push is only forced when asked: %v", got))
		}
		Expect(core.called("jobs.wait")).To(HaveLen(1), "the push should be waited for")
	})
})
