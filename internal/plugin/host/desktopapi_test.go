package host

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/secret"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeApp is the desktop app as the desktop API sees it. It records what it
// was asked to open, each URL as a one-element argv, to notify, and to call
// on the server, which answers with the arguments it got.
type fakeApp struct {
	mu       sync.Mutex
	opened   [][]string
	notified []string // "<plugin> <notification id>"
	called   []string // "<method> <arguments as JSON>"
}

func (a *fakeApp) CallServer(_ context.Context, method string, args []any) (json.RawMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	raw, err := json.Marshal(args)
	a.called = append(a.called, method+" "+string(raw))
	return raw, err
}

func (a *fakeApp) ServerBuild() desktopapi.ServerBuild {
	return desktopapi.ServerBuild{Release: "1.2.3"}
}

func (a *fakeApp) OpenURL(url string) error { return a.OpenTerminal([]string{url}) }

func (a *fakeApp) OpenTerminal(argv []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opened = append(a.opened, argv)
	return nil
}

func (a *fakeApp) Notify(plugin string, n desktopapi.Notification) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.notified = append(a.notified, plugin+" "+n.ID)
	return nil
}

// desktopHarness runs the fake plugin's desktop part as the app does, served
// the desktop API.
type desktopHarness struct {
	*harness
	app     *fakeApp
	api     *desktopapi.API
	prompts *desktopapi.Prompts
	// shown receives the waiting prompts after each change, as the UI does.
	shown chan []desktopapi.Pending
}

func newDesktopHarness(t testing.TB) *desktopHarness {
	t.Helper()
	h := newPartHarness(t, DesktopPart, "ok")
	d := &desktopHarness{harness: h, app: &fakeApp{}, shown: make(chan []desktopapi.Pending, 10)}
	d.prompts = desktopapi.NewPrompts(func(p []desktopapi.Pending) { d.shown <- p })
	d.api = desktopapi.New(h.settings, d.prompts, d.app)
	d.api.Register(h.API())
	h.Start()
	h.expect(t, Starting, Running)
	return d
}

// relay has the fake desktop part call the app's method with args, and
// returns what the plugin received.
func (d *desktopHarness) relay(t testing.TB, method string, args ...any) (json.RawMessage, error) {
	m, _ := json.Marshal(method)
	a, _ := json.Marshal(append([]any{}, args...))
	return d.Call(t.Context(), "fake.Relay", []json.RawMessage{m, a})
}

func (d *desktopHarness) nextShown(t testing.TB) []desktopapi.Pending {
	t.Helper()
	select {
	case p := <-d.shown:
		return p
	case <-time.After(10 * time.Second):
		ginkgo.Fail("the prompts did not change")
		return nil
	}
}

type relayed struct {
	result json.RawMessage
	err    error
}

// ask has the plugin ask prompt, and returns where its answer arrives.
func (d *desktopHarness) ask(t testing.TB, prompt desktopapi.Prompt) <-chan relayed {
	answer := make(chan relayed, 1)
	go func() {
		result, err := d.relay(t, "prompt.ask", prompt)
		answer <- relayed{result, err}
	}()
	return answer
}

var _ = ginkgo.Describe("Desktop plugin API", func() {
	ginkgo.It("returns an answer only to the plugin that asked", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		answer := d.ask(t, desktopapi.Prompt{Kind: desktopapi.Secret, Title: "Passphrase", Message: "Enter the passphrase for key"})
		shown := d.nextShown(t)
		Expect(shown).To(HaveLen(1))
		Expect(shown[0].Plugin).To(Equal("Fake"))
		Expect(shown[0].Kind).To(Equal(desktopapi.Secret))
		Expect(shown[0].Message).To(Equal("Enter the passphrase for key"))
		Expect(d.prompts.Answer(shown[0].ID, secret.New("hunter2"))).To(Succeed())
		if got := <-answer; got.err != nil || string(got.result) != `"hunter2"` {
			ginkgo.Fail(fmt.Sprintf("the plugin got %s, %v", got.result, got.err))
		}
		Expect(d.nextShown(t)).To(BeEmpty())
		Expect(d.logs.String()).NotTo(ContainSubstring("hunter2"))
		Expect(strings.Join(d.Logs("fake", LogLimit), "\n")).NotTo(ContainSubstring("hunter2"))
	})

	ginkgo.It("answers cancelled prompts with null and withdraws prompts on shutdown", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		answer := d.ask(t, desktopapi.Prompt{Kind: desktopapi.HostKey, Title: "New host", Message: "Are you sure?"})
		Expect(d.prompts.Cancel(d.nextShown(t)[0].ID)).To(Succeed())
		if got := <-answer; got.err != nil || string(got.result) != "null" {
			ginkgo.Fail(fmt.Sprintf("a cancelled prompt answered %s, %v", got.result, got.err))
		}
		d.nextShown(t)

		d.ask(t, desktopapi.Prompt{Kind: desktopapi.Text, Title: "Name"})
		d.nextShown(t)
		Expect(d.Disable("fake")).To(Succeed())
		Expect(d.nextShown(t)).To(BeEmpty())
	})

	ginkgo.It("rejects unknown prompt kinds", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		if _, err := d.relay(t, "prompt.ask", desktopapi.Prompt{Kind: "password"}); err == nil || !strings.Contains(err.Error(), `not "password"`) {
			ginkgo.Fail(fmt.Sprintf("err = %v", err))
		}
	})

	ginkgo.It("isolates desktop keychain entries from server secrets", func() {
		t := ginkgo.GinkgoTB()
		plugintest.PrivateKeychain(t)
		d := newDesktopHarness(t)
		Expect(d.relay(t, "keychain.set", "token", "s3cret")).Error().NotTo(HaveOccurred())
		if got, err := d.relay(t, "keychain.get", "token"); err != nil || string(got) != `"s3cret"` {
			ginkgo.Fail(fmt.Sprintf("get = %s, %v", got, err))
		}
		// A server on this computer keeps the same plugin's secrets elsewhere.
		Expect(keychain.Load(settings.Server.Keychain("fake"), "token")).Error().To(MatchError(keychain.ErrNotFound))
		Expect(d.relay(t, "keychain.delete", "token")).Error().NotTo(HaveOccurred())
		if got, err := d.relay(t, "keychain.get", "token"); err != nil || string(got) != "null" {
			ginkgo.Fail(fmt.Sprintf("after delete = %s, %v", got, err))
		}
		Expect(d.relay(t, "keychain.set", "setting:greeting", "x")).Error().To(HaveOccurred(), "a name reached a secret setting's account")
	})

	ginkgo.It("opens pages, applications and terminals", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		for _, call := range []struct {
			method string
			arg    any
			ok     bool
		}{
			{"open.url", "https://example.com/sign-in", true},
			{"open.url", "file:///etc/passwd", false},
			{"open.deepLink", "vscode://file/home/me/repo", true},
			{"open.deepLink", "https://example.com", false},
			{"open.deepLink", "file:///bin/sh", false},
			{"open.terminal", []string{"ssh", "-t", "my host", "stack-orchestrator login"}, true},
			{"open.terminal", []string{}, false},
		} {
			if _, err := d.relay(t, call.method, call.arg); (err == nil) != call.ok {
				ginkgo.Fail(fmt.Sprintf("%s(%v): %v", call.method, call.arg, err))
			}
		}
		want := [][]string{{"https://example.com/sign-in"}, {"vscode://file/home/me/repo"}, {"ssh", "-t", "my host", "stack-orchestrator login"}}
		Expect(d.app.opened).To(Equal(want))
	})

	ginkgo.It("returns notification actions to the originating plugin", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		n := desktopapi.Notification{ID: "approve-1", Title: "Allow the relay?", Actions: []desktopapi.Action{{ID: "allow", Title: "Allow"}}}
		Expect(d.relay(t, "notifications.send", n)).Error().NotTo(HaveOccurred())
		Expect(d.relay(t, "notifications.send", desktopapi.Notification{ID: "untitled"})).Error().To(HaveOccurred(), "sent a notification without a title")
		Expect(d.app.notified).To(Equal([]string{"fake approve-1"}))
		d.api.Act("fake", "approve-1", "allow")
		d.expectLog(t, desktopapi.NotificationActionEvent, `\"id\":\"approve-1\"`, `\"action\":\"allow\"`)
	})

	ginkgo.It("groups menu items under their plugin until it stops", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		items := []desktopapi.MenuItem{{Label: "Relay on port 7481"}, {ID: "restart", Label: "Restart the relay"}}
		Expect(d.relay(t, "menu.set", items)).Error().NotTo(HaveOccurred())
		Expect(d.api.Menus()).To(Equal([]desktopapi.Menu{{Plugin: "fake", Name: "Fake", Items: items}}))
		d.api.Click("fake", "restart")
		d.expectLog(t, desktopapi.MenuClickedEvent, `\"id\":\"restart\"`)

		Expect(d.Disable("fake")).To(Succeed())
		Eventually(d.api.Menus, 10*time.Second, 10*time.Millisecond).Should(BeEmpty())
	})

	ginkgo.It("allows a desktop part to call only its own plugin on the server", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		got, err := d.relay(t, "server.call", "fake.Echo", []any{"hi", 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal(`["hi",2]`))
		for _, method := range []string{"other.Echo", "PluginService.Call", "jobs.start", "fake", "faker.Echo"} {
			Expect(d.relay(t, "server.call", method, []any{})).Error().To(HaveOccurred(), "server.call reached %s", method)
		}
		Expect(d.app.called).To(Equal([]string{`fake.Echo ["hi",2]`}))
	})

	ginkgo.It("identifies the server the app was built for", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		got, err := d.relay(t, "server.build")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal(`{"release":"1.2.3","contract":"","source":""}`))
	})

	ginkgo.It("reads and writes desktop settings", func() {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		Expect(d.relay(t, "settings.set", map[string]any{"greeting": "Hi from here"})).Error().NotTo(HaveOccurred())
		d.expectLog(t, "settings.changed", "Hi from here")
		if got, err := d.relay(t, "settings.get"); err != nil || string(got) != `{"greeting":"Hi from here"}` {
			ginkgo.Fail(fmt.Sprintf("get = %s, %v", got, err))
		}
		Expect(d.relay(t, "settings.set", map[string]any{"greeting": 3})).Error().To(HaveOccurred(), "set settings that do not match the schema")
	})

	ginkgo.It("routes only the desktop part’s own methods to it", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		d := newDesktopHarness(t)
		// fake.Echo is the server part's.
		if _, err := d.Call(ctx, "fake.Echo", []json.RawMessage{[]byte(`1`)}); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("the server part's method reached the desktop part: %v", err))
		}
	})
})
