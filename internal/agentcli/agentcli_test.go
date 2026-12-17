package agentcli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Agent CLI", func() {
	ginkgo.It("detects the installed binary and version", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		script := "#!/bin/sh\necho 'WARNING: cannot update PATH' >&2\necho '2.1.0 (Claude Code)'\n"
		Expect(os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755)).To(Succeed())
		t.Setenv("PATH", dir)
		t.Setenv("HOME", t.TempDir())
		a, _ := Lookup("claude")
		st := Detect(context.Background(), a, t.TempDir())
		Expect(st.Installed).To(BeTrue())
		Expect(st.Version).To(Equal("2.1.0 (Claude Code)"))
		Expect(st.Path).NotTo(BeEmpty())
	})

	ginkgo.It("reports a missing binary", func() {
		t := ginkgo.GinkgoTB()
		t.Setenv("PATH", t.TempDir())
		t.Setenv("HOME", t.TempDir())
		a, _ := Lookup("codex")
		a.Binary = filepath.Join(t.TempDir(), "missing-agent")
		st := Detect(context.Background(), a, t.TempDir())
		Expect(st.Installed).To(BeFalse())
		Expect(st.Install).NotTo(BeEmpty())
	})

	ginkgo.It("checks for sign-in only in the managed home", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		app := t.TempDir()
		script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo '0.1.0'; exit 0; fi\nif [ -n \"$CLAUDE_CONFIG_DIR\" ] && [ \"$CLAUDE_CONFIG_DIR\" = \"" + Home(app, "claude") + "\" ]; then echo '{\"loggedIn\": true, \"email\": \"me@example.com\"}'; else echo '{\"loggedIn\": false}'; fi\n"
		Expect(os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755)).To(Succeed())
		t.Setenv("PATH", dir)
		t.Setenv("HOME", t.TempDir())
		a, _ := Lookup("claude")
		st := Detect(context.Background(), a, app)
		Expect(st.SignedIn).To(BeTrue())
		Expect(st.Account).To(Equal("me@example.com"))
		if _, err := os.Stat(Home(app, "claude")); err != nil {
			ginkgo.Fail("managed home was not created")
		}
	})

	ginkgo.It("isolates each agent in its own home", func() {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		seen := map[string]string{}
		for _, a := range Agents {
			env, err := Env(app, a)
			Expect(err).NotTo(HaveOccurred())
			Expect(env).NotTo(BeEmpty())
			for _, kv := range env {
				_, dir, _ := strings.Cut(kv, "=")
				Expect(dir).To(HavePrefix(Home(app, a.ID)))
				if other, ok := seen[dir]; ok {
					ginkgo.Fail(fmt.Sprintf("%s and %s share %s", a.ID, other, dir))
				}
				seen[dir] = a.ID
				if _, err := os.Stat(dir); err != nil {
					ginkgo.Fail(fmt.Sprintf("%s: %s was not created", a.ID, dir))
				}
			}
		}
	})

	ginkgo.It("returns only the answer on success and preserves failure details", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		a := claude
		a.Binary = filepath.Join(dir, "agent")
		script := `#!/bin/sh
echo "agent startup warning" >&2
echo "Title"
echo
echo "Body"
if [ -f failed ]; then
  printf '%05000d' 0 >&2
  echo "sign in required" >&2
  exit 1
fi
`
		Expect(os.WriteFile(a.Binary, []byte(script), 0o755)).To(Succeed())
		command, err := a.PromptCommand(t.TempDir(), dir, "approval-required", "", "private prompt")
		Expect(err).NotTo(HaveOccurred())
		var lines []string
		Expect(command(ctx, func(line string) { lines = append(lines, line) })).To(Succeed())
		Expect(slices.Equal(lines, []string{"Title", "", "Body"})).To(BeTrue())
		Expect(os.WriteFile(filepath.Join(dir, "failed"), nil, 0o600)).To(Succeed())
		if err := command(ctx, func(string) {}); err == nil || !strings.Contains(err.Error(), "sign in required") || len(err.Error()) > 4500 {
			ginkgo.Fail(fmt.Sprintf("expected bounded error with the final diagnostic, got %v", err))
		}
	})

	ginkgo.It("limits headless runs to the selected permission mode", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		for _, a := range Agents {
			dir := t.TempDir()
			fake := filepath.Join(dir, a.Binary)
			Expect(os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755)).To(Succeed())
			a.Binary = fake
			command, err := a.PromptCommand(t.TempDir(), dir, "approval-required", "my-model", "p")
			Expect(err).NotTo(HaveOccurred())
			var output []string
			Expect(command(ctx, func(line string) { output = append(output, line) })).To(Succeed())
			args := output
			for _, broad := range []string{"bypassPermissions", "danger-full-access", "workspace-write", "--auto", "acceptEdits"} {
				Expect(args).NotTo(ContainElement(broad))
			}
			Expect(args).To(ContainElement("my-model"))
			Expect(args).NotTo(BeEmpty())
			Expect(args[len(args)-1]).To(Equal("p"))
			Expect(a.PromptCommand(t.TempDir(), dir, "yolo", "", "p")).Error().To(HaveOccurred(), "%s accepted an unknown mode", a.ID)
		}
	})

	ginkgo.It("recognises only supported agents", func() {
		if _, ok := Lookup("nope"); ok {
			ginkgo.Fail("an unknown agent was found")
		}
	})

	ginkgo.It("interprets sign-in reports for each tool", func() {
		cases := []struct {
			agent, out string
			ok         bool
			who        string
		}{
			{"claude", `{"loggedIn": true, "email": "me@example.com"}`, true, "me@example.com"},
			{"claude", `{"loggedIn": false}`, false, ""},
			{"codex", "Logged in using ChatGPT\n", true, "ChatGPT"},
			{"codex", "API key configured - sk-fake***1234\nAuthentication is checked when you send a request.\n", true, "API key"},
			{"codex", "Logged in using an API key - sk-fake***1234\n", true, "API key"},
			{"codex", "WARNING: config ignored\nLogged in using ChatGPT\n", true, "ChatGPT"},
			{"codex", "No API key configured\n", false, ""},
			{"codex", "Not logged in\n", false, ""},
			{"opencode", `[{"id":"openai","name":"OpenAI","connections":[{"id":"c1","type":"credential","label":"OpenAI"}]}]`, true, "OpenAI"},
			{"opencode", `[{"id":"opencode","name":"OpenCode Console","connections":[{"id":"c2","type":"credential","label":"Personal"}]}]`, true, "OpenCode Console · Personal"},
			{"opencode", `[{"id":"openai","connections":[{"type":"environment"}]}]`, false, ""},
			{"opencode", `[]`, false, ""},
		}
		for _, c := range cases {
			a, _ := Lookup(c.agent)
			if ok, who := a.signedIn([]byte(c.out)); ok != c.ok || who != c.who {
				ginkgo.Fail(fmt.Sprintf("%s reading %q = %v %q, want %v %q", c.agent, c.out, ok, who, c.ok, c.who))
			}
		}
	})

	ginkgo.It("lists visible Codex models from the managed home", func() {
		t := ginkgo.GinkgoTB()
		app := t.TempDir()
		Expect(os.MkdirAll(Home(app, "codex"), 0o700)).To(Succeed())
		cache := `{"models":[{"slug":"gpt-a","visibility":"list"},{"slug":"gpt-hidden","visibility":"hide"},{"slug":"gpt-b","visibility":"list"}]}`
		Expect(os.WriteFile(filepath.Join(Home(app, "codex"), "models_cache.json"), []byte(cache), 0o600)).To(Succeed())
		a, _ := Lookup("codex")
		got := Models(context.Background(), a, app)
		Expect(got).To(HaveLen(2))
		Expect(got[0]).To(Equal("gpt-a"))
		Expect(got[1]).To(Equal("gpt-b"))
	})

	ginkgo.It("lists OpenCode models for the managed account without a background service", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		script := `#!/bin/sh
case "$*" in
  "models") echo personal/model ;;
  "--standalone models") cat "$XDG_CONFIG_HOME/models" ;;
  *) exit 1 ;;
esac
`
		Expect(os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		a, _ := Lookup("opencode")
		app := t.TempDir()
		config := a.ManagedConfigDir(app)
		Expect(os.MkdirAll(config, 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(config, "models"), []byte("work/first\nwork/second\n"), 0o600)).To(Succeed())
		if got := Models(ctx, a, app); !slices.Equal(got, []string{"work/first", "work/second"}) {
			ginkgo.Fail(fmt.Sprintf("models = %v", got))
		}
	})

	ginkgo.It("signs out every saved OpenCode credential", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		calls := filepath.Join(dir, "calls")
		listing := `[{"id":"opencode","connections":[{"type":"credential","id":"cred_1"},{"type":"oauth","id":"x"}]},{"id":"other","connections":[{"type":"credential","id":"cred_2"}]}]`
		script := "#!/bin/sh\nif [ \"$3\" = list ]; then echo '" + listing + "'; else echo \"$@\" >> " + calls + "; fi\n"
		Expect(os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755)).To(Succeed())
		t.Setenv("PATH", dir)
		a, _ := Lookup("opencode")
		Expect(a.Logout(context.Background(), t.TempDir())).To(Succeed())
		got, _ := os.ReadFile(calls)
		want := "--standalone auth logout opencode cred_1\n--standalone auth logout other cred_2\n"
		Expect(string(got)).To(Equal(want))
	})

	ginkgo.It("uses the tool’s configuration folder on this platform", func() {
		t := ginkgo.GinkgoTB()
		home := t.TempDir()
		t.Setenv("HOME", home)
		for _, v := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
			t.Setenv(v, "")
		}
		want := map[string]string{
			"claude":   home,
			"codex":    filepath.Join(home, ".codex"),
			"opencode": filepath.Join(home, ".config"),
		}
		app := t.TempDir()
		for _, a := range Agents {
			Expect(a.ConfigDir()).To(Equal(want[a.ID]))
			Expect(a.ManagedConfigDir(app)).To(HavePrefix(Home(app, a.ID)))
		}
		t.Setenv("CODEX_HOME", "/elsewhere/codex")
		if a, _ := Lookup("codex"); a.ConfigDir() != "/elsewhere/codex" {
			ginkgo.Fail(fmt.Sprintf("CODEX_HOME was not honoured: %q", a.ConfigDir()))
		}
	})

	ginkgo.It("preserves agent order and managed homes during discovery", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		app := t.TempDir()
		t.Setenv("PATH", dir)
		t.Setenv("HOME", t.TempDir())
		for _, a := range Agents {
			script := "#!/bin/sh\nif [ \"$" + a.configEnv + "\" = \"" + a.ManagedConfigDir(app) + "\" ]; then echo '" + a.ID + "'; fi\n"
			Expect(os.WriteFile(filepath.Join(dir, a.Binary), []byte(script), 0o755)).To(Succeed())
		}
		status := DetectAll(ctx, app)
		Expect(status).To(HaveLen(len(Agents)))
		for i, a := range Agents {
			if st := status[i]; st.ID != a.ID || st.Version != a.ID {
				ginkgo.Fail(fmt.Sprintf("agent %d should report %q from its own home, got %+v", i, a.ID, st))
			}
		}
	})
})
