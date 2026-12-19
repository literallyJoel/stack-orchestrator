package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/agentcli"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeClaude puts a claude command first on PATH. It is signed in once its
// sign-in has been given the code "the-code", which it remembers in state.
func fakeClaude(t testing.TB) (state string) {
	t.Helper()
	state = t.TempDir()
	bin := filepath.Join(t.TempDir(), "agent's bin")
	Expect(os.Mkdir(bin, 0o755)).To(Succeed())
	script := `#!/bin/sh
state=` + shell.Quote(state) + `
echo "$CLAUDE_CONFIG_DIR" > "$state/config-dir"
case "$1" in
--version) echo '2.1.0 (Claude Code)' ;;
auth) case "$2" in
  status) if [ -f "$state/signed-in" ]; then echo '{"loggedIn": true, "email": "me@example.com"}'; else echo '{"loggedIn": false}'; fi ;;
  login) echo 'Open https://auth.example.com/login'; echo 'Paste code here if prompted > '; read code; [ "$code" = the-code ] && touch "$state/signed-in" ;;
  logout) rm -f "$state/signed-in" ;;
  esac ;;
esac
`
	Expect(os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755)).To(Succeed())
	// go stays on PATH for the plugin's build.
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return state
}

type agentsPlugin struct {
	t     testing.TB
	s     *PluginService
	app   string
	login chan json.RawMessage
}

func installAgentsPlugin(t testing.TB) agentsPlugin {
	t.Helper()
	// The plugin's socket path must be short, so the app folder is not t.TempDir.
	app := shortDir(t)
	s := newPluginServiceIn(t, app)
	login := make(chan json.RawMessage, 16)
	s.d.Emit = func(name string, data any) {
		if name == "agents.login" {
			login <- data.(json.RawMessage)
		}
	}
	return agentsPlugin{t, installBuiltPluginOn(t, s, "agents"), app, login}
}

func (a agentsPlugin) call(method string, args ...any) (json.RawMessage, error) {
	a.t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, arg := range args {
		b, err := json.Marshal(arg)
		Expect(err).NotTo(HaveOccurred())
		raw[i] = b
	}
	return a.s.host.Call(a.t.Context(), "agents."+method, raw)
}

func (a agentsPlugin) claude() agentcli.Status {
	a.t.Helper()
	out, err := a.call("Status")
	Expect(err).NotTo(HaveOccurred())
	var all []agentcli.Status
	Expect(json.Unmarshal(out, &all)).To(Succeed())
	for _, st := range all {
		if st.ID == "claude" {
			return st
		}
	}
	ginkgo.Fail(fmt.Sprintf("Status = %s, has no claude", out))
	return agentcli.Status{}
}

func fileText(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

var _ = ginkgo.Describe("Agents plugin", func() {
	ginkgo.It("signs in and out within the managed home", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		state := fakeClaude(t)
		a := installAgentsPlugin(t)
		home := filepath.Join(a.app, "agents", "claude")

		st := a.claude()
		Expect(st.Installed).To(BeTrue())
		Expect(st.Version).To(Equal("2.1.0 (Claude Code)"))
		Expect(st.SignedIn).To(BeFalse())
		Expect(st.Home).To(Equal(home))

		Expect(a.call("Login", "claude")).Error().NotTo(HaveOccurred())
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		submitted := false
		for !st.SignedIn {
			select {
			case raw := <-a.login:
				var event struct {
					State     string `json:"state"`
					NeedsCode bool   `json:"needsCode"`
				}
				Expect(json.Unmarshal(raw, &event)).To(Succeed())
				if event.NeedsCode && !submitted {
					Expect(a.call("LoginSubmit", "claude", "the-code")).Error().NotTo(HaveOccurred())
					submitted = true
				}
				switch event.State {
				case "failed", "cancelled":
					ginkgo.Fail(fmt.Sprintf("login failed: %s", raw))
				case "done":
					st = a.claude()
					Expect(submitted).To(BeTrue())
					Expect(st.SignedIn).To(BeTrue())
				}
			case <-timeout.C:
				ginkgo.Fail(fmt.Sprintf("sign-in did not finish, submitted=%t", submitted))
			}
		}
		Expect(st.Account).To(Equal("me@example.com"))

		Expect(a.call("Logout", "claude")).Error().NotTo(HaveOccurred())
		Expect(a.claude().SignedIn).To(BeFalse())

		raw, err := a.call("SignInCommand", "claude")
		Expect(err).NotTo(HaveOccurred())
		var command string
		Expect(json.Unmarshal(raw, &command)).To(Succeed())
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Stdin = strings.NewReader("the-code\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			ginkgo.Fail(fmt.Sprintf("terminal login: %v\n%s", err, out))
		}
		Expect(fileText(filepath.Join(state, "config-dir"))).To(Equal(home))
		Expect(a.claude().SignedIn).To(BeTrue(), "terminal sign-in did not reach the managed agent")
	})

	ginkgo.It("rejects an unknown agent", func() {
		t := ginkgo.GinkgoTB()
		a := installAgentsPlugin(t)
		for _, method := range []string{"Install", "Login", "Logout", "SignInCommand"} {
			if _, err := a.call(method, "nope"); err == nil || !strings.Contains(err.Error(), "no agent called nope") {
				ginkgo.Fail(fmt.Sprintf("%s of an unknown agent = %v", method, err))
			}
		}
	})

	ginkgo.It("runs npm with its own Node even when the launcher has another version", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		plugintest.Build(t, "../../plugins/agents")
		dir := t.TempDir()
		tools := filepath.Join(dir, "node tools")
		Expect(os.Mkdir(tools, 0o700)).To(Succeed())
		ran := filepath.Join(dir, "ran")
		// A version manager adds Node only to interactive shells.
		script := `#!/bin/sh
case "$1" in
  *i*) export PATH=` + shell.Quote(tools) + ` ;;
  *)   export PATH=` + shell.Quote(dir) + ` ;;
esac
shift
if [ "$1" = -c ]; then shift; fi
exec /bin/sh -c "$@"
`
		Expect(os.WriteFile(filepath.Join(dir, "sh"), []byte(script), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(tools, "npm"), []byte("#!/usr/bin/env node\n"), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\nexit 42\n"), 0o700)).To(Succeed())
		node := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shell.Quote(ran) + "\n"
		Expect(os.WriteFile(filepath.Join(tools, "node"), []byte(node), 0o700)).To(Succeed())
		t.Setenv("HOME", dir)
		t.Setenv("PATH", dir)
		t.Setenv("SHELL", filepath.Join(dir, "sh"))
		// Keep an accidental fallback to a real npm offline and read-only.
		t.Setenv("npm_config_offline", "true")
		t.Setenv("npm_config_dry_run", "true")
		a := installAgentsPlugin(t)

		raw, err := a.call("Install", "claude")
		Expect(err).NotTo(HaveOccurred())
		var job jobs.Info
		Expect(json.Unmarshal(raw, &job)).To(Succeed())
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		if done, err := a.s.d.Jobs.Wait(ctx, job.ID); err != nil || done.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("install job: %+v, %v", done, err))
		}
		Expect(strings.Split(fileText(ran), "\n")).To(Equal([]string{
			filepath.Join(tools, "npm"), "install", "-g", "@anthropic-ai/claude-code",
		}))
	})
})
