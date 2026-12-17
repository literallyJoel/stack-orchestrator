package main

import (
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// agentCore plays a core with the Agents plugin: the agent prints output, and
// every run of it is kept.
func agentCore(output []string, runErr error) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"overlays.list": reply([]map[string]any{{"id": "ov", "repos": []map[string]string{{"repo": "api", "branch": "feat"}, {"repo": "web", "branch": "feat"}}}}),
		"repos.overview": reply([]map[string]any{
			{"name": "api", "path": "/w/api", "defaultBranch": "main", "checkouts": []map[string]any{{"path": "/w/api", "main": true}, {"path": "/w/.worktrees/ov/api", "overlay": "ov"}}},
			{"name": "web", "path": "/w/web", "defaultBranch": "main", "checkouts": []map[string]any{{"path": "/w/web", "main": true}, {"path": "/w/.worktrees/ov/web", "overlay": "ov"}}},
		}),
		"jobs.start":       reply(map[string]any{"id": "j9", "status": "running"}),
		"agents.RunPrompt": func([]any) (any, error) { return nil, runErr },
		"jobs.output":      reply(output),
		"jobs.finish":      reply(nil),
		"overlays.changes": reply(map[string]string{"path": "/w/.worktrees/ov/web"}),
		"repos.status":     reply(map[string]any{"worktrees": []checkout{{Branch: "feat", Overlay: "ov"}}}),
		"repos.compare":    reply(map[string]any{"base": "origin/main", "files": []map[string]any{{"path": "login.go"}}}),
		"repos.checkMerge": func(args []any) (any, error) {
			return map[string]any{"base": "origin/main", "clean": object(args)["repo"] != "web", "conflicts": []string{"README"}}, nil
		},
	}}
}

func assistant(core *fakeCore) *Service {
	return &Service{
		core: core, forge: newGitHub(),
		settings: func() (settings, error) { return settings{AssistAgent: "codex"}, nil },
		assist:   func() error { return nil },
	}
}

// ran is each call to the agent as (agent, folder, mode, prompt).
func ran(core *fakeCore) [][4]string {
	var out [][4]string
	for _, args := range core.called("agents.RunPrompt") {
		out = append(out, [4]string{args[0].(string), args[1].(string), args[2].(string), args[4].(string)})
	}
	return out
}

var _ = ginkgo.Describe("Agent-assisted Git actions", func() {
	ginkgo.It("prevent edits to dirty or mismatched worktrees", func(ctx ginkgo.SpecContext) {
		for _, tc := range []struct{ branch, status string }{{"feat", "?? notes"}, {"other", ""}, {"", ""}} {
			core := agentCore(nil, nil)
			core.handlers["overlays.changes"] = reply(map[string]string{"path": "/w/.worktrees/ov/web", "status": tc.status})
			core.handlers["repos.status"] = reply(map[string]any{"worktrees": []checkout{{Branch: tc.branch, Overlay: "ov"}}})
			if _, err := assistant(core).ResolveConflicts(ctx, "ov"); err == nil || len(ran(core)) != 0 {
				ginkgo.Fail(fmt.Sprintf("agent should not run with checkout %+v, got %v", tc, err))
			}
		}
	})

	ginkgo.It("recheck the branch after conflict resolution", func(ctx ginkgo.SpecContext) {
		core := agentCore([]string{"I could not resolve this."}, nil)
		core.handlers["repos.compare"] = reply(map[string]int{"totalCommits": 1})
		helped, err := assistant(core).ResolveConflicts(ctx, "ov")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("still lacks"))
		Expect(helped).To(BeEmpty())
		Expect(ran(core)).To(HaveLen(1))
	})

	ginkgo.It("require a working directory and summary", func(ctx ginkgo.SpecContext) {
		core := agentCore(nil, nil)
		s := assistant(core)
		if _, err := s.DraftPullRequest(ctx, "gone", "feat"); err == nil || len(ran(core)) != 0 {
			ginkgo.Fail(fmt.Sprintf("draft with missing repo: %v", err))
		}
		Expect(s.SummariseOverlay(ctx, "ov")).Error().To(MatchError(ContainSubstring("no summary")))
	})

	ginkgo.It("draft a pull request using the chosen read-only agent", func(ctx ginkgo.SpecContext) {
		core := agentCore([]string{"# Add login", "", "Adds a login page.", "Look at session.go first."}, nil)

		draft, err := assistant(core).DraftPullRequest(ctx, "api", "feat")
		Expect(err).NotTo(HaveOccurred())
		if want := (PullRequestDraft{Title: "Add login", Body: "Adds a login page.\nLook at session.go first."}); draft != want {
			ginkgo.Fail(fmt.Sprintf("got %+v, want %+v", draft, want))
		}
		runs := ran(core)
		Expect(runs).To(HaveLen(1))
		Expect(runs[0][0]).To(Equal("codex"))
		Expect(runs[0][1]).To(Equal("/w/api"))
		Expect(runs[0][2]).To(Equal(runmode.Supervised))
		Expect(runs[0][3]).To(ContainSubstring(`"feat"`))
		if finished := core.called("jobs.finish"); len(finished) != 1 || finished[0][1] != "" {
			ginkgo.Fail(fmt.Sprintf("the job should end successfully: %v", finished))
		}
	})

	ginkgo.It("provide overlay changes to a read-only summariser", func(ctx ginkgo.SpecContext) {
		core := agentCore([]string{"api adds a login page."}, nil)

		got, err := assistant(core).SummariseOverlay(ctx, "ov")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("api adds a login page."))
		runs := ran(core)
		Expect(runs).To(HaveLen(1))
		Expect(runs[0][2]).To(Equal(runmode.Supervised))
		Expect(runs[0][3]).To(ContainSubstring("login.go"))
	})

	ginkgo.It("resolve conflicts only in affected overlay worktrees", func(ctx ginkgo.SpecContext) {
		core := agentCore([]string{"resolved README"}, nil)
		s := assistant(core)
		s.settings = func() (settings, error) { return settings{AssistAgent: "claude", SyncStrategy: "merge"}, nil }

		helped, err := s.ResolveConflicts(ctx, "ov")
		Expect(err).NotTo(HaveOccurred())
		Expect(helped).To(Equal([]string{"web"}))
		runs := ran(core)
		Expect(runs).To(HaveLen(1))
		Expect(runs[0][0]).To(Equal("claude"))
		Expect(runs[0][1]).To(Equal("/w/.worktrees/ov/web"))
		Expect(runs[0][2]).To(Equal(runmode.Auto))
		for _, want := range []string{"README", "by merge", "Do not push", "origin/main"} {
			Expect(runs[0][3]).To(ContainSubstring(want))
		}
		Expect(core.called("repos.push")).To(BeEmpty(), "nothing is pushed")

		core.handlers["repos.checkMerge"] = func([]any) (any, error) { return map[string]any{"base": "origin/main", "clean": true}, nil }
		Expect(s.ResolveConflicts(ctx, "ov")).Error().To(MatchError(ContainSubstring("would conflict")))
	})

	ginkgo.It("identify the failed agent step and fail its job", func(ctx ginkgo.SpecContext) {
		core := agentCore(nil, errors.New("not signed in"))

		_, err := assistant(core).ResolveConflicts(ctx, "ov")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(Equal("web: not signed in"))
		if finished := core.called("jobs.finish"); len(finished) != 1 || finished[0][1] != "not signed in" {
			ginkgo.Fail(fmt.Sprintf("the job should fail with why: %v", finished))
		}
	})

	ginkgo.It("require the Agents plugin", func(ctx ginkgo.SpecContext) {
		core := agentCore([]string{"x"}, nil)
		s := assistant(core)
		s.assist = func() error { return pluginsdk.ErrUnavailable }

		_, draftErr := s.DraftPullRequest(ctx, "api", "feat")
		_, summaryErr := s.SummariseOverlay(ctx, "ov")
		_, resolveErr := s.ResolveConflicts(ctx, "ov")
		for name, err := range map[string]error{"draft": draftErr, "summary": summaryErr, "resolve": resolveErr} {
			Expect(err).To(MatchError(pluginsdk.ErrUnavailable), "%s", name)
		}
		Expect(core.called("jobs.start")).To(BeEmpty())
		Expect(core.called("agents.RunPrompt")).To(BeEmpty())
		// Everything else works without it.
		if _, err := s.SyncPreview(ctx, "ov"); err != nil {
			ginkgo.Fail(fmt.Sprintf("keeping overlays up to date needs no agent: %v", err))
		}
	})

	ginkgo.It("use the draft’s first line as the title", func() {
		for _, tc := range []struct {
			answer string
			want   PullRequestDraft
		}{
			{"Add login\n\nBody here", PullRequestDraft{Title: "Add login", Body: "Body here"}},
			{"  ## Add login  ", PullRequestDraft{Title: "Add login"}},
		} {
			Expect(parseDraft(tc.answer)).To(Equal(tc.want))
		}
		Expect(parseDraft(" \n ")).Error().To(HaveOccurred(), "an answer with no title should be refused")
	})
})
