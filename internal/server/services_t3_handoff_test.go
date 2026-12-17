package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/runmode"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeT3Token is the access token the fake T3 Code environment accepts.
const fakeT3Token = "token-abc"

// fakeT3 is a T3 Code environment with one project, the repo. It answers the
// calls a handoff makes, and a thread it launches finishes at once. It keeps the
// launches, so a test can see what each thread was asked to do.
type fakeT3 struct {
	url      string
	mu       sync.Mutex
	launches []map[string]any
}

func newFakeT3(t testing.TB, repo string) *fakeT3 {
	t.Helper()
	f := &fakeT3{}
	mux := http.NewServeMux()
	// Installed checks that this answers.
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) { f.serveMCP(w, r, repo) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fakeT3) serveMCP(w http.ResponseWriter, r *http.Request, repo string) {
	var req struct {
		ID     *int            `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.ID == nil { // a notification gets no reply
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+fakeT3Token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "session")
		result = map[string]any{}
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &call)
		result = f.callTool(call.Name, call.Arguments, repo)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
}

// callTool answers one of the tools a handoff uses. Its data comes back as
// structuredContent, as T3 Code's tools return it.
func (f *fakeT3) callTool(name string, args map[string]any, repo string) map[string]any {
	var data any
	switch name {
	case "orchestrator_capabilities":
		data = map[string]any{"runtimeMode": runmode.FullAccess, "providers": []any{map[string]any{
			"providerInstanceId": "instance",
			"displayName":        "Fake provider",
			"models":             []any{map[string]any{"id": "gpt-test", "label": "GPT test"}},
		}}}
	case "t3_project_list":
		data = map[string]any{"projects": []any{map[string]any{"id": "project-1", "title": "Repo", "workspaceRoot": repo}}}
	case "t3_thread_launch":
		f.mu.Lock()
		f.launches = append(f.launches, args)
		f.mu.Unlock()
		data = map[string]any{"threadId": "thread-1"}
	case "t3_thread_read":
		data = map[string]any{
			"thread": map[string]any{"threadId": "thread-1", "status": "completed"},
			"items":  []any{map[string]any{"type": "assistant_message", "text": "Done."}},
		}
	default:
		return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "unknown tool " + name}}}
	}
	return map[string]any{"structuredContent": data}
}

// launched returns the arguments of each thread the fake was asked to launch.
func (f *fakeT3) launched() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.launches
}

// installT3 installs and starts the t3 plugin, signed in to a fake T3 Code
// environment that has repo as a project.
func installT3(t testing.TB, s *PluginService, repo string) *fakeT3 {
	t.Helper()
	installBuiltPluginOn(t, s, "t3")
	plugintest.PrivateKeychain(t) // after the build, which needs go on PATH
	f := newFakeT3(t, repo)
	setT3BaseURL(t, s, f.url)
	saveT3SignIn(t, s, fakeT3Token, "orchestration:read orchestration:operate")
	return f
}

func saveT3SignIn(t testing.TB, s *PluginService, token, scope string) {
	t.Helper()
	prefs, err := s.Settings("t3")
	Expect(err).NotTo(HaveOccurred())
	signIn, err := json.Marshal(map[string]any{
		"baseUrl": prefs["baseUrl"], "clientId": "c",
		"token": map[string]any{"accessToken": token, "scope": scope},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(keychain.Save(settings.Server.Keychain("t3"), "signIn", string(signIn))).To(Succeed())
}

// setT3BaseURL saves the T3 address and waits until the plugin has it, since
// the plugin takes settings changes as an event.
func setT3BaseURL(t testing.TB, s *PluginService, baseURL string) {
	t.Helper()
	Expect(s.SetSettings("t3", map[string]any{"baseUrl": baseURL})).To(Succeed())
	ctx := t.Context()
	Eventually(func() string {
		out, err := s.host.Call(ctx, "t3.Status", nil)
		Expect(err).NotTo(HaveOccurred())
		var st struct{ Preferences struct{ BaseURL string } }
		Expect(json.Unmarshal(out, &st)).To(Succeed())
		return st.Preferences.BaseURL
	}, 5*time.Second, 10*time.Millisecond).Should(Equal(baseURL))
}

var _ = ginkgo.Describe("T3 handoffs", func() {
	ginkgo.It("clear the code on cancellation and permit a new sign-in", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		// Keep discovery pending until the job is cancelled.
		stop := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		}))
		defer server.Close()
		defer close(stop)

		bin := t.TempDir()
		script := `#!/bin/sh
if [ "$3" = create ]; then
  echo '{"credential":"test-code"}'
fi
`
		Expect(os.WriteFile(filepath.Join(bin, "t3"), []byte(script), 0o755)).To(Succeed())
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		s := newPluginService(t)
		signIn := make(chan json.RawMessage, 8)
		s.d.Emit = func(name string, data any) {
			if name == "t3.signin" {
				signIn <- data.(json.RawMessage)
			}
		}
		installBuiltPluginOn(t, s, "t3")
		plugintest.PrivateKeychain(t)
		setT3BaseURL(t, s, server.URL)
		ctx, cancel := context.WithTimeout(specCtx, 10*time.Second)
		defer cancel()
		expectCode := func(want string) {
			t.Helper()
			select {
			case raw := <-signIn:
				var event struct{ Code string }
				if err := json.Unmarshal(raw, &event); err != nil || event.Code != want {
					ginkgo.Fail(fmt.Sprintf("unexpected sign-in event %s, %v", raw, err))
				}
			case <-ctx.Done():
				ginkgo.Fail(fmt.Sprintf("missing sign-in event for %q", want))
			}
		}
		for range 2 {
			raw, err := s.host.Call(ctx, "t3.Connect", nil)
			Expect(err).NotTo(HaveOccurred())
			var job jobs.Info
			Expect(json.Unmarshal(raw, &job)).To(Succeed())
			expectCode("test-code")
			Expect(s.host.Call(ctx, "t3.Connect", nil)).Error().To(HaveOccurred(), "accepted two simultaneous sign-ins")
			Expect(s.d.Jobs.Cancel(job.ID)).To(Succeed())
			expectCode("")
			if final, err := s.d.Jobs.Wait(ctx, job.ID); err != nil || final.Status != jobs.Cancelled {
				ginkgo.Fail(fmt.Sprintf("cancelled job = %+v, %v", final, err))
			}
		}
	})

	ginkgo.It("track sign-in when reporting readiness", func() {
		t := ginkgo.GinkgoTB()
		h := installHandoffPlugins(t)
		installT3(t, h.s, t.TempDir())

		var overview struct {
			Providers []struct {
				ID     string
				Name   string
				Plugin bool
				Ready  bool
			}
		}
		checkReady := func(want bool) {
			t.Helper()
			h.call("Overview", &overview)
			for _, p := range overview.Providers {
				if p.ID == "t3" {
					Expect(p.Name).To(Equal("T3 Code"))
					Expect(p.Plugin).To(BeTrue())
					Expect(p.Ready).To(Equal(want))
					return
				}
			}
			ginkgo.Fail(fmt.Sprintf("T3 is not listed as a provider: %+v", overview.Providers))
		}
		checkReady(true)
		saveT3SignIn(t, h.s, "revoked", "")
		checkReady(false)
	})

	ginkgo.It("show read-only projects without offering or launching threads", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		repo := t.TempDir()
		h := installHandoffPlugins(t)
		f := installT3(t, h.s, repo)
		saveT3SignIn(t, h.s, fakeT3Token, "orchestration:read")

		var opts struct {
			Project *struct{ ID string }
			Modes   []runmode.Mode
		}
		h.call("Options", &opts, "t3", repo)
		Expect(opts.Project).NotTo(BeNil())
		Expect(opts.Project.ID).To(Equal("project-1"))
		Expect(opts.Modes).To(BeEmpty())
		req, _ := json.Marshal(map[string]any{
			"repoPath": repo, "prompt": "Commit the work.", "provider": "t3",
			"choice": map[string]any{"providerInstanceId": "instance", "model": "gpt-test"},
		})
		_, err := h.s.host.Call(ctx, "handoff.Start", []json.RawMessage{req})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Read-only"))
		Expect(f.launched()).To(BeEmpty())
	})

	ginkgo.It("require a separate sign-in for a different T3 address", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := installHandoffPlugins(t)
		repo := t.TempDir()
		original := installT3(t, h.s, repo)
		other := newFakeT3(t, repo)
		setT3BaseURL(t, h.s, other.url)
		raw, err := h.s.host.Call(ctx, "t3.Status", nil)
		Expect(err).NotTo(HaveOccurred())
		var status struct{ Connected, HasSignIn bool }
		if err := json.Unmarshal(raw, &status); err != nil || status.Connected || !status.HasSignIn {
			ginkgo.Fail(fmt.Sprintf("a sign-in for another address should be saved but disconnected: %s, %v", raw, err))
		}
		args := []json.RawMessage{json.RawMessage(`""`)}
		Expect(h.s.host.Call(ctx, "t3.Options", args)).Error().To(HaveOccurred(), "the new address showed projects without a sign-in")
		setT3BaseURL(t, h.s, original.url+"/")
		if _, err := h.s.host.Call(ctx, "t3.Options", args); err != nil {
			ginkgo.Fail(fmt.Sprintf("switching back to the original address: %v", err))
		}
	})

	ginkgo.It("run a T3 thread inside the handoff job", func() {
		t := ginkgo.GinkgoTB()
		repo := t.TempDir()
		h := installHandoffPlugins(t)
		f := installT3(t, h.s, repo)

		out := h.start(map[string]any{
			"title": "t", "prompt": "Commit the work.", "repoPath": repo, "provider": "t3",
			"choice": map[string]any{"providerInstanceId": "instance", "model": "gpt-test"},
		}, jobs.Succeeded)
		Expect(out).To(ContainSubstring("Started on gpt-test, thread thread-1."))
		Expect(out).To(ContainSubstring("Done."))
		launches := f.launched()
		Expect(launches).To(HaveLen(1))
		if msg, _ := launches[0]["message"].(string); !strings.HasPrefix(msg, "Commit the work.") {
			ginkgo.Fail(fmt.Sprintf("the thread got the message %q", msg))
		}
		Expect(launches[0]["projectId"]).To(Equal("project-1"))
		if sel, _ := launches[0]["modelSelection"].(map[string]any); sel["instanceId"] != "instance" || sel["model"] != "gpt-test" {
			ginkgo.Fail(fmt.Sprintf("the thread ran on %v, want the chosen model", sel))
		}
	})
})
