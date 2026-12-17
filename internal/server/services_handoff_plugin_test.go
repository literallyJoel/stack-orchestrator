package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The handoff plugin runs with the agents plugin it requires and, in some
// tests, testdata/provider, a plugin that contributes handoff.provider.

type handoffPlugins struct {
	t testing.TB
	s *PluginService
}

func installHandoffPlugins(t testing.TB, others ...string) handoffPlugins {
	t.Helper()
	s := newPluginService(t)
	installBuiltPluginOn(t, s, "agents")
	installBuiltPluginOn(t, s, "handoff")
	for _, id := range others {
		installPluginFrom(t, s, "testdata/"+id)
	}
	return handoffPlugins{t, s}
}

// call calls a handoff.* method and decodes its result into result, if given.
func (h handoffPlugins) call(method string, result any, args ...any) {
	h.t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, arg := range args {
		raw[i], _ = json.Marshal(arg)
	}
	out, err := h.s.host.Call(h.t.Context(), "handoff."+method, raw)
	Expect(err).NotTo(HaveOccurred())
	if result != nil {
		Expect(json.Unmarshal(out, result)).To(Succeed())
	}
}

// start starts a handoff and returns its job's output once it has ended, which
// must be as status.
func (h handoffPlugins) start(req map[string]any, status jobs.Status) string {
	h.t.Helper()
	var job struct{ ID string }
	h.call("Start", &job, req)
	final, err := h.s.d.Jobs.Wait(h.t.Context(), job.ID)
	out, _ := h.s.d.Jobs.Output(job.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(final.Status).To(Equal(status))
	return strings.Join(out, "\n")
}

// fakeAgents puts claude, codex and opencode commands first on PATH, which
// print the folder they run in and their arguments, and fail when given the
// model "broken".
func fakeAgents(t testing.TB) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\necho \"ran $(basename \"$0\") in $PWD: $*\"\ncase \"$*\" in *\" broken \"*) exit 1;; esac\n"
	for _, name := range []string{"claude", "codex", "opencode"} {
		Expect(os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755)).To(Succeed())
	}
	// go stays on PATH for the plugins' build.
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

var _ = ginkgo.Describe("Handoff service", func() {
	ginkgo.Context("routes CLI handoffs through the Agents plugin", func() {
		for _, agent := range []string{"claude", "codex", "opencode"} {
			ginkgo.It(agent, func() {
				t := ginkgo.GinkgoTB()
				fakeAgents(t)
				h := installHandoffPlugins(t)
				repo := t.TempDir()

				out := h.start(map[string]any{"title": "t", "prompt": "Commit the work.", "repoPath": repo, "provider": agent, "cliModel": "m1"}, jobs.Succeeded)
				Expect(out).To(ContainSubstring("ran " + agent + " in " + repo + ": "))
				Expect(out).To(ContainSubstring(" m1 Commit the work."))
			})
		}
	})

	ginkgo.It("falls back to a backup CLI model", func() {
		t := ginkgo.GinkgoTB()
		fakeAgents(t)
		h := installHandoffPlugins(t)
		h.call("SetSettings", nil, map[string]any{"cliModels": map[string]any{"claude": map[string]any{"model": "broken", "backups": []string{"good"}}}})

		out := h.start(map[string]any{"title": "t", "prompt": "Commit the work.", "repoPath": t.TempDir(), "provider": "claude"}, jobs.Succeeded)
		Expect(out).To(ContainSubstring("Claude Code (broken) did not finish"))
		Expect(out).To(ContainSubstring("Trying the backup Claude Code (good)."))
		Expect(out).To(ContainSubstring("An earlier attempt with Claude Code (broken) stopped"))
	})

	ginkgo.It("runs provider attempts inside the handoff job", func() {
		t := ginkgo.GinkgoTB()
		fakeAgents(t)
		h := installHandoffPlugins(t, "provider")

		var overview struct {
			Providers []struct {
				ID     string
				Name   string
				Plugin bool
				Ready  bool
			}
		}
		h.call("Overview", &overview)
		if p := overview.Providers[0]; p.ID != "provider" || p.Name != "Fake provider" || !p.Plugin || !p.Ready {
			ginkgo.Fail(fmt.Sprintf("providers = %+v", overview.Providers))
		}
		var options map[string]any
		h.call("Options", &options, "provider", "/repo")
		Expect(options["folder"]).To(Equal("/repo"))
		Expect(options["modes"]).NotTo(BeNil())

		out := h.start(map[string]any{"title": "t", "prompt": "Commit the work.", "repoPath": "/repo", "provider": "provider", "choice": map[string]any{"model": "m"}}, jobs.Succeeded)
		// The provider wrote into the handoff's job, and was given the message.
		Expect(out).To(ContainSubstring("ran failed: Commit the work."))
		Expect(out).To(ContainSubstring("first did not finish: it broke"))
		// The backup's label shows Start had the choice, and the saved mode.
		Expect(out).To(ContainSubstring("Trying the backup model m in auto."))
		Expect(out).To(ContainSubstring("ran finished: An earlier attempt with first stopped"))
	})

	ginkgo.It("warns that disabling Agents stops handoffs", func() {
		t := ginkgo.GinkgoTB()
		h := installHandoffPlugins(t)
		dependents, err := h.s.Dependents("agents")
		Expect(err).NotTo(HaveOccurred())
		Expect(dependents).To(HaveLen(1))
		Expect(dependents[0].Plugin).To(Equal("handoff"))
		Expect(dependents[0].Required).To(BeTrue())
	})

	// Exercise a first install from a local file with a real catalogue dependency,
	// then change the dependency through the same service the UI uses.
	ginkgo.It("follows the required Agents plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		agents, err := os.ReadFile("../../plugins/agents/plugin.json")
		Expect(err).NotTo(HaveOccurred())
		archive := writePluginArchive(t, string(agents), map[string][]byte{
			"bin/agents": plugintest.Build(t, "../../plugins/agents"),
		})
		data, err := os.ReadFile(archive)
		Expect(err).NotTo(HaveOccurred())
		sum := sha256.Sum256(data)
		dir := filepath.Dir(archive)
		c := catalogue.Catalogue{Plugins: map[string][]catalogue.Version{
			"agents": {{Version: "0.1.0", Archives: map[string]catalogue.Archive{
				catalogue.Platform: {URL: filepath.Base(archive), SHA256: hex.EncodeToString(sum[:])},
			}}},
		}}
		index, err := json.Marshal(c)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(filepath.Join(dir, "catalogue.json"), index, 0o600)).To(Succeed())
		s.catalogueURL = serveRelease(t, dir).catalogueURL
		installBuiltPluginOn(t, s, "handoff")
		waitForState(s, "agents", host.Running)

		Expect(s.Disable("agents")).To(Succeed())
		waitForState(s, "handoff", host.Stopped)
		if st := s.host.States()["handoff"]; !strings.Contains(st.Message, "agents") {
			ginkgo.Fail(fmt.Sprintf("paused without explaining the dependency: %+v", st))
		}
		_, err = s.host.Call(ctx, "handoff.Overview", nil)
		if e, ok := errors.AsType[*rpc.Error](err); !ok || e.Code != rpc.CodeNotRunning {
			ginkgo.Fail(fmt.Sprintf("call while paused = %v, want not running", err))
		}
		Expect(s.Enable("agents")).To(Succeed())
		waitForState(s, "handoff", host.Running)
		Expect(s.Disable("handoff")).To(Succeed())
		Expect(s.Disable("agents")).To(Succeed())
		Expect(s.Enable("agents")).To(Succeed())
		waitForState(s, "agents", host.Running)
		if st, err := s.store.State(); err != nil || st["handoff"].Enabled {
			ginkgo.Fail(fmt.Sprintf("an explicit disable was lost: %+v, %v", st, err))
		}
	})
})
