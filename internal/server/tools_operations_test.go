package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// newAgentTools is the agents' tools over d, whose core tools run on a core API
// of their own. plugins may be nil.
func newAgentTools(d *Deps, plugins pluginTools) *agentTools {
	return &agentTools{d: d, core: newCoreTools(d, rpc.NewServer(nil)), plugins: plugins}
}

func callTool[T any](t testing.TB, a *agentTools, name string, args map[string]any) (T, error) {
	t.Helper()
	return callToolAs[T](t, t.Context(), a, name, args)
}

// callToolAs runs the core tool through its core API method, as the MCP plugin
// does, with ctx, which carries who is calling it. The result is decoded from
// the JSON an agent would read.
func callToolAs[T any](t testing.TB, ctx context.Context, a *agentTools, name string, args map[string]any) (T, error) {
	t.Helper()
	var out T
	for _, tool := range coreapi.Tools() {
		if tool.Name != name {
			continue
		}
		result, err := a.core.call(ctx, tool.Method, args)
		if err != nil {
			return out, err
		}
		Expect(json.Unmarshal(result, &out)).To(Succeed(), "%s", name)
		return out, nil
	}
	ginkgo.Fail(fmt.Sprintf("tool %s is missing", name))
	return out, nil
}

// startedJob is the result of a tool that starts a job.
type startedJob struct {
	Job jobs.Info `json:"job"`
}

var _ = ginkgo.Describe("Overlay tools", func() {
	ginkgo.It("allow branch changes before worktrees exist", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		repo := gittest.NewRepo(t, root, "api")
		gittest.Run(t, repo, "branch", "review")
		agent := newAgentTools(d, nil)
		if _, err := callTool[any](t, agent, "overlay_create", map[string]any{
			"id": "qa", "repos": []config.OverlayRepo{{Repo: "api", Branch: "main"}},
		}); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		switchBranch := func(branch string) jobs.Info {
			t.Helper()
			change, err := callTool[startedJob](t, agent, "overlay_set_branch", map[string]any{
				"id": "qa", "repo": "api", "branch": branch,
			})
			return waitJob(t, d, change.Job, err)
		}
		Expect(switchBranch("review").Status).To(Equal(jobs.Succeeded))
		overlays := &OverlayService{d: d}
		views, err := overlays.List()
		Expect(err).NotTo(HaveOccurred())
		Expect(views).To(HaveLen(1))
		Expect(views[0].Repos[0].Branch).To(Equal("review"))
		Expect(views[0].Worktrees[0].Exists).To(BeFalse())
		info, err := overlays.Use("qa")
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		path := views[0].Worktrees[0].Path
		Expect(gittest.Run(t, path, "branch", "--show-current")).To(Equal("review"))
		Expect(os.Rename(path, filepath.Join(root, "moved"))).To(Succeed())
		Expect(switchBranch("main").Status).To(Equal(jobs.Failed))
	})

	ginkgo.It("restore the previous selection after a failed switch", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		file := filepath.Join(root, "compose.yml")
		Expect(os.WriteFile(file, []byte("services: {}\n"), 0600)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(root, "docker"), []byte("#!/bin/sh\ncase \" $* \" in *' config '*) echo '{\"services\":{}}';; esac\n"), 0700)).To(Succeed())
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "local", ComposeFiles: []string{file}})
			set.ActiveStackID = "local"
			set.PutOverlay(config.Overlay{ID: "preview"})
			set.PutOverlay(config.Overlay{ID: "broken", Repos: []config.OverlayRepo{{Repo: "absent", Branch: "main"}}})
			return nil
		})).To(Succeed())
		m := newAgentTools(&Deps{AppDir: app, Jobs: jobs.NewManager(nil)}, nil)
		run := func(name, id string, status jobs.Status, active string) {
			t.Helper()
			result, err := callTool[startedJob](t, m, name, map[string]any{"id": id})
			Expect(err).NotTo(HaveOccurred())
			info := result.Job
			ctx, cancel := context.WithTimeout(specCtx, 10*time.Second)
			defer cancel()
			completed, err := m.d.Jobs.Wait(ctx, info.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(completed.Status).To(Equal(status), "%s", name)
			set, err := config.LoadSettings(root)
			Expect(err).NotTo(HaveOccurred())
			Expect(set.ActiveOverlayID).To(Equal(active), "%s", name)
		}
		run("overlay_activate", "preview", jobs.Succeeded, "preview")
		run("overlay_activate", "broken", jobs.Failed, "preview")
		run("overlay_restore_previous", "", jobs.Succeeded, "")
	})
})
