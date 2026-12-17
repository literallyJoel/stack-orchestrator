package handoff

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// runHandoff starts a handoff with core's agents, runs its job, and returns
// the prompts the agents plugin was asked to run.
func runHandoff(t testing.TB, core *fakeCore, app string, req Request) []string {
	t.Helper()
	job, err := Start(t.Context(), app, core, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(job(t.Context(), func(string) {})).To(Succeed())
	return core.ran
}

type transientProvider struct {
	fakeCore
	listed bool
}

func (c *transientProvider) Contributors(context.Context, string) ([]string, error) {
	if c.listed {
		return nil, nil
	}
	c.listed = true
	return []string{"example"}, nil
}

func (c *transientProvider) CallContributor(_ context.Context, _, method string, result any, _ ...any) error {
	var reply string
	switch method {
	case "handoff.provider.Status":
		reply = `{"name":"Example","installed":true,"ready":true}`
	case "handoff.provider.Start":
		reply = `[{"label":"Example","data":{}}]`
	case "handoff.provider.Run":
		reply = `{"outcome":"pending"}`
	default:
		return fmt.Errorf("unexpected call %s", method)
	}
	return json.Unmarshal([]byte(reply), result)
}

var _ = ginkgo.Describe("Starting a handoff", func() {
	ginkgo.It("reports fallback to a backup model", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app, repo := t.TempDir(), t.TempDir()
		core := noPlugins()
		Expect(SaveSettings(ctx, app, core, Settings{DefaultProvider: "claude", CLIModels: map[string]CLIModels{"claude": {Model: "broken", Backups: []string{"good"}}}})).To(Succeed())
		got := runHandoff(t, core, app, Request{Title: "t", Prompt: "Commit the work.", RepoPath: repo})
		Expect(got).To(HaveLen(2))
		Expect(got[0]).To(HavePrefix("claude " + repo + " auto broken:"))
		Expect(got[1]).To(HavePrefix("claude " + repo + " auto good:"))
		Expect(got[0]).NotTo(ContainSubstring("earlier attempt"))
		Expect(got[1]).To(ContainSubstring("An earlier attempt with Claude Code (broken)"))
		for _, r := range got {
			Expect(r).To(ContainSubstring("Commit the work."))
			Expect(r).To(ContainSubstring("Do not push"))
		}
	})

	ginkgo.It("prefers a model selected for this run", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		core := noPlugins()
		Expect(SaveSettings(ctx, app, core, Settings{DefaultProvider: "claude", CLIModels: map[string]CLIModels{"claude": {Model: "saved"}}})).To(Succeed())
		if got := runHandoff(t, core, app, Request{Title: "t", Prompt: "p", RepoPath: t.TempDir(), CLIModel: "chosen"}); len(got) != 1 || !strings.Contains(got[0], " chosen:") {
			ginkgo.Fail(fmt.Sprintf("runs = %q", got))
		}
	})

	ginkgo.It("passes the chosen model only to the primary agent", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		core := noPlugins()
		h := Settings{
			DefaultProvider: "claude", BackupProviders: []string{"codex"},
			CLIModels: map[string]CLIModels{"codex": {Model: "saved"}},
		}
		Expect(SaveSettings(ctx, app, core, h)).To(Succeed())
		got := runHandoff(t, core, app, Request{Prompt: "Do it.", RepoPath: t.TempDir(), CLIModel: "broken"})
		Expect(got).To(HaveLen(2))
		Expect(got[1]).To(ContainSubstring(" saved:"))
	})

	ginkgo.It("uses one provider snapshot and stops fallback on unknown outcomes", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		Expect(SaveSettings(ctx, app, noPlugins(), Settings{BackupProviders: []string{"claude"}})).To(Succeed())
		core := &transientProvider{}
		job, err := Start(ctx, app, core, Request{Prompt: "Do it.", RepoPath: t.TempDir()})
		Expect(err).NotTo(HaveOccurred())
		err = job(ctx, func(string) {})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("pending"))
		Expect(core.ran).To(BeEmpty())
	})

	ginkgo.It("requires a repository folder for CLI agents", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		Expect(Start(ctx, t.TempDir(), noPlugins(), Request{Title: "t", Prompt: "p", Provider: "claude"})).Error().To(HaveOccurred(), "a handoff with no repo folder was started")
	})

	ginkgo.It("passes the saved mode to the CLI agent", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		core := noPlugins()
		Expect(SaveSettings(ctx, app, core, Settings{DefaultProvider: "claude", RuntimeMode: runmode.Supervised})).To(Succeed())
		if got := runHandoff(t, core, app, Request{Title: "t", Prompt: "p", RepoPath: t.TempDir()}); len(got) != 1 || !strings.Contains(got[0], " "+runmode.Supervised+" ") {
			ginkgo.Fail(fmt.Sprintf("runs = %q", got))
		}
	})

	ginkgo.It("selects the first ready provider without a default", func() {
		t := ginkgo.GinkgoTB()
		// Of the fake core's agents, only Claude Code is ready.
		if got := runHandoff(t, noPlugins(), t.TempDir(), Request{Title: "t", Prompt: "p", RepoPath: t.TempDir()}); len(got) != 1 || !strings.HasPrefix(got[0], "claude ") {
			ginkgo.Fail(fmt.Sprintf("runs = %q", got))
		}
	})
})
