package main

import (
	"errors"
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// leavingCore plays a core where overlay ov is active, with the given
// unpushed commits by repo, and the user answers the approval with answer.
func leavingCore(unpushed []UnpushedRepo, answer bool) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"overlays.list":     reply([]map[string]any{{"id": "other"}, {"id": "ov", "active": true}}),
		"overlays.unpushed": reply(map[string]any{"repos": unpushed}),
		"approvals.request": reply(answer),
	}}
}

// rolloutCore plays a core where origin has the commits named in pushed.
func rolloutCore(pushed ...string) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"repos.commitPushed": func(args []any) (any, error) {
			commit := object(args)["commit"].(string)
			if commit == "broken" {
				return nil, errors.New("git failed")
			}
			for _, p := range pushed {
				if p == commit {
					return map[string]any{"pushed": true}, nil
				}
			}
			return map[string]any{"pushed": false}, nil
		},
		"jobs.log": reply(nil),
	}}
}

func rollout(stage, stack string, commits map[string]string) stepRequest {
	var req stepRequest
	req.Stage, req.Rollout.Stack, req.Rollout.Job, req.Rollout.Commits = stage, stack, "j1", commits
	return req
}

func settingsOf(set settings) func() (settings, error) {
	return func() (settings, error) { return set, nil }
}

var _ = ginkgo.Describe("Git safeguards", func() {
	ginkgo.It("require confirmation before leaving an overlay with unpushed work", func(ctx ginkgo.SpecContext) {
		unpushed := []UnpushedRepo{{Repo: "api", Branch: "feat", Unpushed: 2}, {Repo: "docs", Branch: "feat"}, {Repo: "web", Branch: "feat", Unpushed: 1}}

		denied := leavingCore(unpushed, false)
		got, err := (&Service{core: denied}).gate(ctx, gateRequest{Point: "overlay.beforeActivate"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Outcome).To(Equal("refused"))
		Expect(got.Reason).To(ContainSubstring("overlay ov"))
		Expect(got.Reason).To(ContainSubstring("api (2), web (1)"))
		asked := denied.called("approvals.request")
		Expect(asked).To(HaveLen(1))
		Expect(asked[0][1]).To(Equal("interrupting"))
		Expect(asked[0][2].(string)).To(ContainSubstring("api (2), web (1)"))

		confirmed := leavingCore(unpushed, true)
		if got, err := (&Service{core: confirmed}).gate(ctx, gateRequest{}); err != nil || got.Outcome != "allowed" {
			ginkgo.Fail(fmt.Sprintf("a confirmed switch got %+v, %v", got, err))
		}
	})

	ginkgo.It("allow leaving a fully pushed or inactive overlay without a prompt", func(ctx ginkgo.SpecContext) {
		pushed := leavingCore([]UnpushedRepo{{Repo: "api", Branch: "feat"}}, false)
		if got, err := (&Service{core: pushed}).gate(ctx, gateRequest{}); err != nil || got.Outcome != "allowed" {
			ginkgo.Fail(fmt.Sprintf("got %+v, %v", got, err))
		}
		Expect(pushed.called("approvals.request")).To(BeEmpty(), "the user was asked although nothing would be lost")

		none := &fakeCore{handlers: map[string]func([]any) (any, error){"overlays.list": reply([]map[string]any{{"id": "ov"}})}}
		if got, err := (&Service{core: none}).gate(ctx, gateRequest{}); err != nil || got.Outcome != "allowed" {
			ginkgo.Fail(fmt.Sprintf("with no active overlay got %+v, %v", got, err))
		}
	})

	ginkgo.It("block builds when the rollout commit is missing from origin", func(ctx ginkgo.SpecContext) {
		core := rolloutCore("aaaaaaaaaaaa")
		s := &Service{core: core, settings: settingsOf(settings{})}

		err := s.deployStep(ctx, rollout("beforeBuild", "shop", map[string]string{"api": "aaaaaaaaaaaa", "web": "bbbbbbbbbbbb"}))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("web bbbbbbb"))
		Expect(err.Error()).NotTo(ContainSubstring("api"))
		Expect(s.deployStep(ctx, rollout("beforeBuild", "shop", map[string]string{"api": "aaaaaaaaaaaa"}))).To(Succeed())
		Expect(s.deployStep(ctx, rollout("beforeBuild", "shop", map[string]string{"api": "broken"}))).To(HaveOccurred(), "a rollout whose commits cannot be checked should be stopped, not assumed pushed")
	})

	ginkgo.It("apply the optional per-stack deployment check only before a build", func(ctx ginkgo.SpecContext) {
		core := rolloutCore()
		s := &Service{core: core, settings: settingsOf(settings{AllowUnpushedDeploys: []string{"scratch"}})}
		unpushed := map[string]string{"api": "ccccccccc"}

		Expect(s.deployStep(ctx, rollout("beforeBuild", "scratch", unpushed))).To(Succeed())
		Expect(s.deployStep(ctx, rollout("beforeBuild", "shop", unpushed))).To(HaveOccurred(), "another stack should still be checked")
		Expect(s.deployStep(ctx, rollout("afterRollout", "shop", unpushed))).To(Succeed())
		Expect(len(core.called("repos.commitPushed"))).To(BeNumerically("==", 1))
	})
})
