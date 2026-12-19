package host

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// install puts a plugin with no parts into the harness's store.
func (h *harness) install(t testing.TB, id, version string, enabled bool) *manifest.Manifest {
	t.Helper()
	data := fmt.Sprintf(`{"id": %q, "name": %q, "version": %q, "contracts": {"protocol": "^0.1.0"}}`, id, id, version)
	plugintest.Install(t, h.store, data)
	Expect(h.store.SetEnabled(id, enabled)).To(Succeed())
	m, err := manifest.Parse([]byte(data))
	Expect(err).NotTo(HaveOccurred())
	return m
}

var _ = ginkgo.Describe("Optional features", func() {
	ginkgo.It("explain why each required plugin is unavailable", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		m, err := manifest.Parse([]byte(`{"id": "git", "name": "Git", "version": "0.1.0", "contracts": {"protocol": "^0.1.0"},
		"dependencies": {"optional": ["agents", {"id": "forge", "version": "^0.2.0"}]},
		"features": [{"id": "agentAssist", "label": "Help from agents", "plugins": ["agents"]},
			{"id": "pullRequests", "label": "Pull requests", "plugins": ["forge"]}]}`))
		Expect(err).NotTo(HaveOccurred())
		reasons := func() [2]string {
			var out [2]string
			lookup := h.FeatureLookup()
			for i, f := range lookup(m) {
				Expect(f.Available).To(Equal((len(f.Missing) == 0)))
				if !f.Available {
					out[i] = f.Missing[0].Reason
				}
			}
			return out
		}

		Expect(reasons()).To(Equal([2]string{"not installed", "not installed"}))
		agents := h.install(t, "agents", "0.1.0", false)
		if got := reasons(); got[0] != "disabled" {
			ginkgo.Fail(fmt.Sprintf("agents installed but disabled: %q", got[0]))
		}
		Expect(h.store.SetEnabled("agents", true)).To(Succeed())
		if got := reasons(); got[0] != "stopped" {
			ginkgo.Fail(fmt.Sprintf("agents enabled but not running: %q", got[0]))
		}
		h.setLive("agents", &live{m: agents})
		if got := reasons(); got[0] != "" {
			ginkgo.Fail(fmt.Sprintf("agents running: %q, want available", got[0]))
		}
		h.setLive("agents", nil)
		if got := reasons(); got[0] != "stopped" {
			ginkgo.Fail(fmt.Sprintf("agents stopped again: %q", got[0]))
		}

		// The dependency's range applies, as the feature's own would.
		h.setLive("forge", &live{m: h.install(t, "forge", "0.1.0", true)})
		if got := reasons(); got[1] != "version ^0.2.0 needed, 0.1.0 installed" {
			ginkgo.Fail(fmt.Sprintf("forge at a version outside the range: %q", got[1]))
		}
	})

	ginkgo.It("report incompatible required versions", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.install(t, "agents", "0.1.0", true)
		m := &manifest.Manifest{ID: "git", Dependencies: manifest.Dependencies{Required: []manifest.Dependency{
			{ID: "agents", Version: "^0.2.0"},
			{ID: "absent", Version: "^1.0.0"}, // brought in by the install, so not reported
		}}}
		got, err := h.UnmetVersions(m)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0]).To(Equal("git needs agents version ^0.2.0 needed, 0.1.0 installed"))
	})

	ginkgo.It("updates running plugins when availability or its reason changes", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)
		expectFeature := func(change string) {
			Eventually(func() string {
				for _, line := range slices.Backward(h.Logs("fake", LogLimit)) {
					if strings.Contains(line, "plugin.features") {
						return line
					}
				}
				return ""
			}, 10*time.Second).Should(ContainSubstring(change))
		}
		// Told as it becomes ready, before any call can reach it.
		expectFeature(`\"reason\":\"not installed\"`)

		archive := filepath.Join(t.TempDir(), "owner.zip")
		sum := writeArchive(t, archive, map[string][]byte{
			"plugin.json": []byte(`{"id":"owner","name":"Owner","version":"1.0.0","contracts":{"protocol":"^0.1.0","coreApi":"^0.1.0"},
       "server":{"command":["bin/fake","ok","1.0.0","owner"]}}`),
			"bin/fake": fakePlugin,
		})
		if _, _, err := h.store.Install(archive, sum, nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		Expect(h.Restart("owner")).To(Succeed())
		expectFeature(`\"reason\":\"disabled\"`)
		Expect(h.Enable("owner")).To(Succeed())
		expectFeature(`\"available\":true`)
		Expect(h.Disable("owner")).To(Succeed())
		expectFeature(`\"reason\":\"disabled\"`)
		Expect(h.Remove("owner")).To(Succeed())
		expectFeature(`\"reason\":\"not installed\"`)
	})

	ginkgo.It("expose the state of declared dependencies only", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.install(t, "agents", "0.1.0", false)
		h.setLive("git", &live{m: &manifest.Manifest{ID: "git", Dependencies: manifest.Dependencies{
			Optional: []manifest.Dependency{{ID: "agents"}, {ID: "forge"}},
		}}})
		ctx := identity.WithCaller(specCtx, identity.Plugin("git"))

		got, err := h.dependencyStates(ctx, []string{"agents", "forge"})
		Expect(err).NotTo(HaveOccurred())
		want := []Status{{Plugin: "agents", State: Stopped, Message: "disabled"}, {Plugin: "forge", State: Stopped, Message: "not installed"}}
		Expect(slices.Equal(got, want)).To(BeTrue())
		if _, err := h.dependencyStates(ctx, []string{"fake"}); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("a plugin it does not depend on: %v, want error 3", err))
		}
	})
})
