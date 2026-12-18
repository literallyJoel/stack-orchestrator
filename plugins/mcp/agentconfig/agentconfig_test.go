package agentconfig_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/agentcli"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func registration(t testing.TB, id, path string) agentconfig.Registration {
	t.Helper()
	for _, a := range agentconfig.Agents(agentconfig.ServerName) {
		if a.ID == id {
			a.Own.Path = path
			return a.Own
		}
	}
	ginkgo.Fail(fmt.Sprintf("no MCP registration for %q", id))
	return agentconfig.Registration{}
}

var entry = agentconfig.Entry{URL: "http://127.0.0.1:47137/mcp", Token: "secret-token"}

func checkJSONFile(t testing.TB, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	Expect(err).NotTo(HaveOccurred())
	var gotDoc, wantDoc any
	decode := func(s string, dst *any) {
		d := json.NewDecoder(strings.NewReader(s))
		d.UseNumber()
		Expect(d.Decode(dst)).To(Succeed())
	}
	decode(string(b), &gotDoc)
	decode(want, &wantDoc)
	Expect(gotDoc).To(Equal(wantDoc))
}

var _ = ginkgo.Describe("Agent registration", func() {
	ginkgo.Context("preserves unrelated JSON settings", func() {
		for _, tc := range []struct{ agent, original, registered string }{
			{"claude", `{"numStartups":9007199254740993,"mcpServers":{"other":{"type":"stdio"}}}`,
				`{"numStartups":9007199254740993,"mcpServers":{"other":{"type":"stdio"},"stack-orchestrator":{"type":"http","url":"http://127.0.0.1:47137/mcp","headers":{"Authorization":"Bearer secret-token"}}}}`},
			{"opencode", `{"model":"x","mcp":{"servers":{"other":{"type":"local"}}}}`,
				`{"model":"x","mcp":{"servers":{"other":{"type":"local"},"stack-orchestrator":{"type":"remote","url":"http://127.0.0.1:47137/mcp","headers":{"Authorization":"Bearer secret-token"}}}}}`},
		} {
			ginkgo.It(tc.agent, func() {
				t := ginkgo.GinkgoTB()
				path := filepath.Join(t.TempDir(), "config.json")
				Expect(os.WriteFile(path, []byte(tc.original), 0o600)).To(Succeed())
				f := registration(t, tc.agent, path)
				change, err := f.Apply(entry)
				Expect(err).NotTo(HaveOccurred())
				Expect(change.Action).To(Equal("add"))
				Expect(change.Snippet).NotTo(ContainSubstring(entry.Token))
				checkJSONFile(t, path, tc.registered)
				Expect(f.Remove()).Error().NotTo(HaveOccurred())
				checkJSONFile(t, path, tc.original)
			})
		}
	})

	ginkgo.It("creates missing Claude configuration", func() {
		t := ginkgo.GinkgoTB()
		path := filepath.Join(t.TempDir(), "sub", ".mcp.json")
		Expect(registration(t, "claude", path).Apply(entry)).Error().NotTo(HaveOccurred())
		b, err := os.ReadFile(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(b)).To(ContainSubstring("stack-orchestrator"))
	})

	ginkgo.It("leaves unreadable or unexpected configuration intact", func() {
		t := ginkgo.GinkgoTB()
		for _, original := range []string{`null`, `{not json`, `{} {broken`, `{} {}`, `{"mcp":"another tool's setting"}`, `{"mcp":{"servers":[]}}`} {
			path := filepath.Join(t.TempDir(), "config.json")
			Expect(os.WriteFile(path, []byte(original), 0o600)).To(Succeed())
			f := registration(t, "opencode", path)
			Expect(f.State(entry)).Error().To(HaveOccurred(), "status accepted %q", original)
			Expect(f.Apply(entry)).Error().To(HaveOccurred(), "apply accepted %q", original)
			Expect(f.Remove()).Error().To(HaveOccurred(), "remove accepted %q", original)
			if b, err := os.ReadFile(path); err != nil || string(b) != original {
				ginkgo.Fail(fmt.Sprintf("config = %q, %v", b, err))
			}
		}
	})

	ginkgo.It("updates Codex idempotently and removes only its managed block", func() {
		t := ginkgo.GinkgoTB()
		path := filepath.Join(t.TempDir(), "config.toml")
		Expect(os.WriteFile(path, []byte("model = \"gpt\"\n\n[profiles.fast]\nmodel = \"small\"\n"), 0o600)).To(Succeed())
		for i := 0; i < 2; i++ {
			Expect(registration(t, "codex", path).Apply(entry)).Error().NotTo(HaveOccurred())
		}
		b, _ := os.ReadFile(path)
		s := string(b)
		Expect(strings.Count(s, "[mcp_servers.stack-orchestrator]")).To(BeNumerically("==", 1))
		Expect(s).To(ContainSubstring(`model = "gpt"`))
		Expect(s).To(ContainSubstring("[profiles.fast]"))
		Expect(registration(t, "codex", path).Remove()).Error().NotTo(HaveOccurred())
		b, _ = os.ReadFile(path)
		Expect(string(b)).NotTo(ContainSubstring("stack-orchestrator"))
		Expect(string(b)).To(ContainSubstring("[profiles.fast]"))
	})

	ginkgo.It("hides the token in Codex snippets", func() {
		t := ginkgo.GinkgoTB()
		path := filepath.Join(t.TempDir(), "config.toml")
		c, err := registration(t, "codex", path).Apply(entry)
		Expect(err).NotTo(HaveOccurred())
		Expect(c.Snippet).NotTo(ContainSubstring("secret-token"))
		Expect(c.Snippet).To(ContainSubstring("<token>"))
	})

	ginkgo.It("distinguishes current and stale entries", func() {
		t := ginkgo.GinkgoTB()
		for _, a := range agentcli.Agents {
			path := filepath.Join(t.TempDir(), "config")
			f := registration(t, a.ID, path)
			Expect(f.State(entry)).To(Equal(agentconfig.Missing))
			Expect(f.Apply(entry)).Error().NotTo(HaveOccurred())
			Expect(f.State(entry)).To(Equal(agentconfig.Current))
			Expect(f.State(agentconfig.Entry{URL: entry.URL, Token: "rotated"})).To(Equal(agentconfig.Stale))
		}
	})

	ginkgo.Context("rejects ambiguous ownership of Codex settings", func() {
		const begin = "# BEGIN stack-orchestrator (managed by Stack Orchestrator)\n"
		const end = "# END stack-orchestrator\n"
		const server = "[mcp_servers.\"stack-orchestrator\"]\nurl = 'local'\n"
		for name, text := range map[string]string{
			"missing end":      begin + server,
			"missing start":    server + end,
			"reversed markers": end + server + begin,
			"extra marker":     begin + server + end + end,
			"misplaced start":  begin + "model = 'mine'\n" + server + end,
			"misplaced end":    begin + server + end + "user_field = 1\n",
			"invalid TOML":     "broken = [\n",
		} {
			ginkgo.It(name, func() {
				t := ginkgo.GinkgoTB()
				path := filepath.Join(t.TempDir(), "config.toml")
				Expect(os.WriteFile(path, []byte(text), 0600)).To(Succeed())
				f := registration(t, "codex", path)
				Expect(f.State(entry)).Error().To(HaveOccurred(), "ambiguous registration accepted")
				Expect(f.Apply(entry)).Error().To(HaveOccurred(), "ambiguous registration overwritten")
				Expect(f.Remove()).Error().To(HaveOccurred(), "ambiguous registration removed")
				if b, err := os.ReadFile(path); err != nil || string(b) != text {
					ginkgo.Fail(fmt.Sprintf("user config changed: %q, %v", b, err))
				}
			})
		}
	})

	ginkgo.It("preserves literal markers and formatting in Codex", func() {
		t := ginkgo.GinkgoTB()
		text := "instructions = '''\r\n# BEGIN stack-orchestrator (managed by Stack Orchestrator)\r\n# END stack-orchestrator\r\n'''\r\n\r\n"
		path := filepath.Join(t.TempDir(), "config.toml")
		Expect(os.WriteFile(path, []byte(text), 0600)).To(Succeed())
		f := registration(t, "codex", path)
		Expect(f.Apply(entry)).Error().NotTo(HaveOccurred())
		if state, err := f.State(entry); state != agentconfig.Current || err != nil {
			ginkgo.Fail(fmt.Sprintf("state = %v, %v", state, err))
		}
		Expect(f.Remove()).Error().NotTo(HaveOccurred())
		if b, err := os.ReadFile(path); err != nil || string(b) != text {
			ginkgo.Fail(fmt.Sprintf("round trip = %q, %v", b, err))
		}
	})

	ginkgo.It("leaves a sealed inline server table intact", func() {
		t := ginkgo.GinkgoTB()
		path := filepath.Join(t.TempDir(), "config.toml")
		text := "mcp_servers = {other = {url = 'other'}}\n"
		Expect(os.WriteFile(path, []byte(text), 0600)).To(Succeed())
		Expect(registration(t, "codex", path).Apply(entry)).Error().To(HaveOccurred(), "appended a table to a sealed inline table")
		if b, err := os.ReadFile(path); err != nil || string(b) != text {
			ginkgo.Fail(fmt.Sprintf("user config changed: %q, %v", b, err))
		}
	})

	ginkgo.It("retains user-owned Codex registrations on disable", func() {
		t := ginkgo.GinkgoTB()
		for _, text := range []string{
			"[mcp_servers.\"stack-orchestrator\"]\nurl = 'local'\n",
			"mcp_servers = {'stack-orchestrator' = {url = 'local'}}\n",
		} {
			path := filepath.Join(t.TempDir(), "config.toml")
			Expect(os.WriteFile(path, []byte(text), 0600)).To(Succeed())
			f := registration(t, "codex", path)
			if state, err := f.State(entry); state != agentconfig.Stale || err != nil {
				ginkgo.Fail(fmt.Sprintf("state = %v, %v", state, err))
			}
			Expect(f.Apply(entry)).Error().To(HaveOccurred(), "accepted existing user registration")
			if change, err := f.Remove(); err != nil || change.Action != "none" {
				ginkgo.Fail(fmt.Sprintf("disable = %+v, %v", change, err))
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != text {
				ginkgo.Fail(fmt.Sprintf("user config changed: %q, %v", b, err))
			}
		}
	})

	ginkgo.It("previews exactly what will be written", func() {
		t := ginkgo.GinkgoTB()
		t.Setenv("HOME", t.TempDir())
		for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
			t.Setenv(key, "")
		}
		appDir := t.TempDir()
		agents := agentconfig.Agents(agentconfig.ServerName)
		Expect(agents).To(HaveLen(len(agentcli.Agents)))
		for _, a := range agents {
			managed := a.Managed(appDir)
			Expect(a.Own.Path).NotTo(Equal(managed.Path))
			for _, r := range []agentconfig.Registration{a.Own, managed} {
				preview := r.Preview(agentconfig.Entry{URL: entry.URL})
				if _, err := os.Stat(preview.Path); !os.IsNotExist(err) {
					ginkgo.Fail(fmt.Sprintf("preview wrote %s", preview.Path))
				}
				written, err := r.Apply(entry)
				Expect(err).NotTo(HaveOccurred())
				Expect(preview).To(Equal(written))
				Expect(preview.Snippet).NotTo(ContainSubstring(entry.Token))
				Expect(r.State(entry)).To(Equal(agentconfig.Current))
			}
		}
	})
})
