package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/agentconfig"
	"github.com/literallyJoel/stack-orchestrator/plugins/mcp/mcpserver"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeApp is the desktop app as the relay sees it: its keychain, and a
// connected server whose mcp.Relay answers with reply.
type fakeApp struct {
	mu       sync.Mutex
	keychain map[string]string
	relayed  []mcpserver.Request
	reply    mcpserver.Response
}

func (a *fakeApp) Call(_ context.Context, method string, result any, args ...any) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out any
	switch method {
	case "keychain.get":
		if v, ok := a.keychain[args[0].(string)]; ok {
			out = v
		}
	case "keychain.set":
		a.keychain[args[0].(string)] = args[1].(string)
	case "server.call":
		if args[0] != "mcp.Relay" {
			return fmt.Errorf("the relay called %v", args[0])
		}
		a.relayed = append(a.relayed, args[1].([]any)[0].(mcpserver.Request))
		out = a.reply
	default:
		return fmt.Errorf("unexpected call %s", method)
	}
	if result == nil {
		return nil
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

// newService returns the relay over an app folder of its own, and the fake
// app. Agents' configs are in a home folder of their own too.
func newService(t testing.TB) (*Service, *fakeApp) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, a := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(a, "")
	}
	app := &fakeApp{keychain: map[string]string{}, reply: mcpserver.Response{Status: http.StatusOK, Body: `{"jsonrpc":"2.0","id":1,"result":{}}`, Session: "s1"}}
	s := &Service{
		app:     app,
		emit:    func(string, any) error { return nil },
		dataDir: t.TempDir(),
	}
	t.Cleanup(s.stop)
	return s, app
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// post sends an MCP request to the relay's port as an agent would.
func post(t testing.TB, port int, token, session, body string) (*http.Response, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpserver.URL(port), strings.NewReader(body))
	Expect(err).NotTo(HaveOccurred())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Mcp-Session-Id", session)
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp, string(out)
}

var _ = ginkgo.Describe("Desktop MCP relay", func() {
	ginkgo.It("requires its token before forwarding agent requests", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s, app := newService(t)
		port := freePort(t)
		Expect(s.save(state{Port: port, Agents: []string{}})).To(Succeed())
		Expect(s.RelayToken()).Error().To(HaveOccurred(), "a token was given out while the relay is off")
		Expect(s.RelayApply(ctx, nil, true)).Error().NotTo(HaveOccurred())
		token, err := s.RelayToken()
		Expect(err).NotTo(HaveOccurred())
		Expect(token).NotTo(BeEmpty())
		Expect(app.keychain[tokenName]).To(Equal(token), "the token was not kept in the plugin's keychain")

		const message = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		if resp, _ := post(t, port, "wrong", "", message); resp.StatusCode != http.StatusUnauthorized {
			ginkgo.Fail(fmt.Sprintf("a request with the wrong token got %d", resp.StatusCode))
		}
		resp, body := post(t, port, token, "earlier-session", message)
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		Expect(body).To(Equal(app.reply.Body))
		Expect(resp.Header.Get("Mcp-Session-Id")).To(Equal("s1"))
		Expect(app.relayed).To(HaveLen(1))
		Expect(app.relayed[0]).To(Equal((mcpserver.Request{Body: message, Session: "earlier-session"})))

		// Turning the last connection off stops the relay.
		Expect(s.RelayApply(ctx, nil, false)).Error().NotTo(HaveOccurred())
		Expect(s.RelayToken()).Error().To(HaveOccurred(), "the relay is still on")
	})

	ginkgo.It("resumes the saved agent with the same token", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s, app := newService(t)
		port := freePort(t)
		Expect(s.save(state{Port: port})).To(Succeed())
		Expect(s.RelayApply(ctx, []string{"claude"}, false)).Error().NotTo(HaveOccurred())
		token := app.keychain[tokenName]
		s.stop()
		s.resume(ctx)
		if resp, _ := post(t, port, token, "", `{}`); resp.StatusCode != http.StatusOK {
			ginkgo.Fail(fmt.Sprintf("saved token refused after restart: %d", resp.StatusCode))
		}
		status, err := s.RelayStatus()
		Expect(err).NotTo(HaveOccurred())
		Expect(status.Running).To(BeTrue())
		Expect(status.URL).To(Equal(mcpserver.URL(port)))
		if selected := status.Agents[0]; selected.ID != "claude" || !selected.Selected || selected.State != agentconfig.Current {
			ginkgo.Fail(fmt.Sprintf("claude = %+v", selected))
		}
	})

	ginkgo.It("preserves relay state and settings for unknown agents", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s, app := newService(t)
		Expect(s.RelayApply(ctx, []string{"claude", "unknown"}, true)).Error().To(HaveOccurred(), "accepted an unknown agent")
		status, err := s.RelayStatus()
		Expect(err).NotTo(HaveOccurred())
		Expect(status.Manual).To(BeFalse())
		Expect(status.Running).To(BeFalse())
		Expect(app.keychain).To(BeEmpty())
		for _, agent := range status.Agents {
			Expect(agent.Selected).To(BeFalse())
		}
	})
})
