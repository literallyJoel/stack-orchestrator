package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	files "github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// newMCPServer is a server over the app folder app that runs the real agents
// and mcp plugins, and then the others named, whose tools agents see.
func newMCPServer(t testing.TB, app string, others ...string) (*Server, *PluginService) {
	t.Helper()
	s := New(app, func() {})
	t.Cleanup(s.plugins.Stop)
	ps := &PluginService{d: s.Deps, store: store.Open(app), host: s.plugins, settings: s.pluginSettings}
	for _, id := range append([]string{"agents", "mcp"}, others...) {
		installBuiltPluginOn(t, ps, id)
	}
	return s, ps
}

// agent is an agent connected to the MCP plugin through its relay, as the
// desktop app connects the agents on its own computer.
type agent struct {
	t       testing.TB
	srv     *Server
	session string
}

func connectAgent(t testing.TB, srv *Server, name string) *agent {
	t.Helper()
	a := &agent{t: t, srv: srv}
	_, a.session = a.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"` + name + `"}}}`)
	Expect(a.session).NotTo(BeEmpty(), "the MCP plugin gave the agent no session")
	return a
}

// send relays one MCP request and returns the reply's body and session.
func (a *agent) send(body string) (reply, session string) {
	a.t.Helper()
	request, err := json.Marshal(map[string]string{"body": body, "session": a.session})
	Expect(err).NotTo(HaveOccurred())
	out, err := a.srv.RPC.Call(a.t.Context(), "mcp.Relay", []json.RawMessage{request})
	Expect(err).NotTo(HaveOccurred())
	var resp struct{ Body, Session string }
	Expect(json.Unmarshal(out, &resp)).To(Succeed())
	return resp.Body, resp.Session
}

type listedTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func (a *agent) tools() []listedTool {
	a.t.Helper()
	body, _ := a.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var reply struct{ Result struct{ Tools []listedTool } }
	Expect(json.Unmarshal([]byte(body), &reply)).To(Succeed())
	return reply.Result.Tools
}

// waitForTools waits until the tool list has the n tools: the MCP plugin reads
// it again when a plugin's state changes, just after the change.
func (a *agent) waitForTools(n int) []listedTool {
	a.t.Helper()
	var tools []listedTool
	waitUntil("the tool list to settle", func() bool {
		tools = a.tools()
		return len(tools) == n
	})
	return tools
}

// call runs a tool and returns what the agent reads, and whether it is an error.
func (a *agent) call(name string, args map[string]any) (text string, isError bool) {
	a.t.Helper()
	params, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	Expect(err).NotTo(HaveOccurred())
	body, _ := a.send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":` + string(params) + `}`)
	var reply struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil || len(reply.Result.Content) == 0 {
		ginkgo.Fail(fmt.Sprintf("the reply to %s was %s, %v", name, body, err))
	}
	return reply.Result.Content[0].Text, reply.Result.IsError
}

// callMCP calls a method of the mcp plugin, as the app does.
func callMCP[T any](t testing.TB, srv *Server, method string, args ...any) T {
	t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, arg := range args {
		var err error
		if raw[i], err = json.Marshal(arg); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
	}
	out, err := srv.RPC.Call(t.Context(), "mcp."+method, raw)
	Expect(err).NotTo(HaveOccurred())
	var result T
	Expect(json.Unmarshal(out, &result)).To(Succeed())
	return result
}

type action struct {
	Name string
	Ask  bool
}

// asks returns whether each tool that is not read-only asks first, by name.
func asks(t testing.TB, srv *Server) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, a := range callMCP[[]action](t, srv, "Actions") {
		out[a.Name] = a.Ask
	}
	return out
}

// askedFor collects the approval requests the apps are sent.
func askedFor(srv *Server) <-chan approvals.Request {
	asked := make(chan approvals.Request, 4)
	srv.Deps.approvals.Emit = func(name string, data any) {
		if name == approvals.RequestedEvent {
			asked <- data.(approvals.Request)
		}
	}
	return asked
}

func jsonEqual(t testing.TB, a, b any) bool {
	t.Helper()
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	Expect(err1).To(BeNil())
	Expect(err2).To(BeNil())
	return bytes.Equal(x, y)
}

var _ = ginkgo.Describe("MCP plugin", func() {
	ginkgo.It("exposes core and plugin tools to agents", func() {
		t := ginkgo.GinkgoTB()
		srv, ps := newMCPServer(t, shortDir(t), "t3")
		a := connectAgent(t, srv, "claude-code")

		want := capturedTools(t)
		got := a.waitForTools(len(want) + 1) // the core's tools and t3.link_thread
		for i, w := range want {
			if g := got[i]; g.Name != w.Name || g.Description != w.Description+" ["+w.Tier+"]" || !jsonEqual(t, g.InputSchema, w.InputSchema) {
				ginkgo.Fail(fmt.Sprintf("tool %d is %+v, want %+v", i, g, w))
			}
		}
		if link := got[len(want)]; link.Name != "t3.link_thread" || !strings.HasSuffix(link.Description, "[reversible]") {
			ginkgo.Fail(fmt.Sprintf("the plugin's tool is %+v", link))
		}

		defaults := asks(t, srv)
		for _, w := range want {
			if w.Tier != "read" && defaults[w.Name] != w.AsksFirst {
				ginkgo.Fail(fmt.Sprintf("%s asks first = %v, want %v", w.Name, defaults[w.Name], w.AsksFirst))
			}
		}
		if ask, ok := defaults["t3.link_thread"]; !ok || ask {
			ginkgo.Fail(fmt.Sprintf("t3.link_thread asks first = %v (listed %v)", ask, ok))
		}

		Expect(ps.Disable("t3")).To(Succeed())
		remaining := a.waitForTools(len(want))
		for i, w := range want {
			Expect(remaining[i].Name).To(Equal(w.Name))
		}
	})

	ginkgo.It("requests approval and audits the call", func() {
		t := ginkgo.GinkgoTB()
		app := shortDir(t)
		srv, _ := newMCPServer(t, app)
		asked := askedFor(srv)
		a := connectAgent(t, srv, "claude-code")
		workspace := t.TempDir()
		call := func(approve bool) (string, bool) {
			t.Helper()
			type outcome struct {
				text    string
				isError bool
			}
			done := make(chan outcome, 1)
			go func() {
				text, isError := a.call("workspace_set", map[string]any{"path": workspace})
				done <- outcome{text, isError}
			}()
			var req approvals.Request
			select {
			case req = <-asked:
			case <-time.After(10 * time.Second):
				ginkgo.Fail("the call did not ask the user")
			}
			Expect(req.Tool).To(Equal("workspace_set"))
			Expect(req.Client).To(Equal("claude-code"))
			Expect(req.Caller).To(Equal("plugin:mcp"))
			Expect(req.Badge).To(Equal("interrupting"))
			Expect(req.Summary).To(ContainSubstring(workspace))
			Expect((&ApprovalService{d: srv.Deps}).Decide(req.ID, approve)).To(Succeed())
			out := <-done
			return out.text, out.isError
		}

		if text, isError := call(false); !isError || !strings.Contains(text, "was not approved") {
			ginkgo.Fail(fmt.Sprintf("a declined call answered %q, error %v", text, isError))
		}
		if root, _ := config.ReadWorkspace(app); root == workspace {
			ginkgo.Fail("a declined call changed the workspace")
		}
		if text, isError := call(true); isError {
			ginkgo.Fail(fmt.Sprintf("an approved call failed: %s", text))
		}
		Expect(config.ReadWorkspace(app)).To(Equal(workspace))

		entries := callMCP[[]approvals.AuditEntry](t, srv, "Audit", 10)
		Expect(entries).To(HaveLen(2))
		for i, want := range []approvals.Result{approvals.ResultOK, approvals.ResultDeclined} {
			if e := entries[i]; e.Tool != "workspace_set" || e.Client != "claude-code" || e.Caller != "plugin:mcp" || e.Tier != "interrupting" || e.Result != want {
				ginkgo.Fail(fmt.Sprintf("entry %d = %+v, want result %s", i, e, want))
			}
		}
	})

	ginkgo.It("notifies apps when a call is logged", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := shortDir(t)
		Expect(config.WriteWorkspace(app, t.TempDir())).To(Succeed())
		srv, _ := newMCPServer(t, app)
		a := connectAgent(t, srv, "claude-code")
		a.waitForTools(len(capturedTools(t))) // the plugin watches the core's events before it lists the tools

		logged := make(chan approvals.AuditEntry, 4)
		server, client := net.Pipe()
		go srv.RPC.ServeConn(server)
		appClient, err := rpc.NewClient(ctx, client, func(name string, data json.RawMessage) {
			var entry approvals.AuditEntry
			if name == "mcp.audit" && json.Unmarshal(data, &entry) == nil {
				logged <- entry
			}
		})
		Expect(err).NotTo(HaveOccurred())
		ginkgo.DeferCleanup(appClient.Close)

		if text, isError := a.call("workspace_describe", nil); isError {
			ginkgo.Fail(fmt.Sprintf("workspace_describe failed: %s", text))
		}
		select {
		case entry := <-logged:
			Expect(entry.Client).To(Equal("claude-code"))
			Expect(entry.Tool).To(Equal("workspace_describe"))
			Expect(entry.Result).To(Equal(approvals.ResultOK))
		case <-time.After(10 * time.Second):
			ginkgo.Fail("the apps were not told about the logged call")
		}
	})

	ginkgo.It("withdraws pending approvals on workspace change", func() {
		t := ginkgo.GinkgoTB()
		srv, _ := newMCPServer(t, shortDir(t))
		asked := askedFor(srv)
		a := connectAgent(t, srv, "claude-code")
		done := make(chan string, 1)
		go func() {
			text, _ := a.call("stack_down", nil)
			done <- text
		}()
		var req approvals.Request
		select {
		case req = <-asked:
		case <-time.After(10 * time.Second):
			ginkgo.Fail("the call did not ask the user")
		}
		Expect((&SettingsService{d: srv.Deps}).SetWorkspaceRoot(t.TempDir())).To(Succeed())
		Expect((&ApprovalService{d: srv.Deps}).Decide(req.ID, true)).To(HaveOccurred(), "the approval survived the change of workspace")
		Expect(<-done).To(ContainSubstring("was not approved"))
	})

	ginkgo.It("preserves approval preferences across restarts", func() {
		t := ginkgo.GinkgoTB()
		srv, ps := newMCPServer(t, shortDir(t))
		asked := askedFor(srv)

		check := func(when string) {
			t.Helper()
			got := asks(t, srv)
			Expect(got["workspace_set"]).To(BeFalse())
			Expect(got["overlay_create"]).To(BeTrue())
			Expect(got["stack_up"]).To(BeFalse())
			Expect(got["stack_down"]).To(BeTrue())
		}
		callMCP[any](t, srv, "SetConfirmation", "workspace_set", false)
		callMCP[any](t, srv, "SetConfirmation", "overlay_create", true)
		callMCP[any](t, srv, "SetConfirmation", "stack_up", false)
		check("after saving")

		a := connectAgent(t, srv, "codex")
		if text, isError := a.call("workspace_set", map[string]any{"path": t.TempDir()}); isError || len(asked) != 0 {
			ginkgo.Fail(fmt.Sprintf("a tool the user chose not to ask about asked, or failed: %s", text))
		}

		Expect(ps.Disable("mcp")).To(Succeed())
		waitForState(ps, "mcp", host.Stopped)
		Expect(ps.Enable("mcp")).To(Succeed())
		waitForState(ps, "mcp", host.Running)
		check("after turning mcp off and on")
	})

	ginkgo.It("reuses its saved port and token", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		app := shortDir(t)
		for _, id := range []string{"agents", "mcp"} {
			plugintest.Build(t, "../../plugins/"+id)
		}
		plugintest.PrivateKeychain(t) // after the builds, which need go on PATH
		t.Setenv("HOME", t.TempDir())
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		Expect(ln.Close()).To(Succeed())
		path := filepath.Join(app, "plugin-data", "mcp", "state.json")
		Expect(files.WriteJSON(path, map[string]int{"port": port})).To(Succeed())
		srv, ps := newMCPServer(t, app)
		callMCP[any](t, srv, "Enable")
		token, err := keychain.Load("Stack Orchestrator MCP", "default")
		Expect(err).NotTo(HaveOccurred())
		Expect(token).NotTo(BeEmpty())

		post := func(token string) int {
			t.Helper()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			Expect(err).NotTo(HaveOccurred())
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			Expect(err).NotTo(HaveOccurred())
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode == http.StatusOK && !strings.Contains(string(body), "workspace_describe") {
				ginkgo.Fail(fmt.Sprintf("the tool list is %s", body))
			}
			return resp.StatusCode
		}
		Expect(post(token)).To(Equal(http.StatusOK))
		Expect(post("another")).To(Equal(http.StatusUnauthorized))

		// Turning the plugin off ends the listener, and on again brings it back.
		Expect(ps.Disable("mcp")).To(Succeed())
		waitForState(ps, "mcp", host.Stopped)
		Expect(ps.Enable("mcp")).To(Succeed())
		waitForState(ps, "mcp", host.Running)
		Expect(post(token)).To(Equal(http.StatusOK))
	})

	// This spec checks that the capability is needed on its own: a plugin with
	// tools may call the core's tools as itself but not as an agent.
	ginkgo.It("restricts agent identity to plugins declaring agent calls", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := New(shortDir(t), nil)
		for id, capabilities := range map[string]string{"serves": `"tools", "agentCalls"`, "lists": `"tools"`} {
			plugintest.Install(t, srv.installedPlugins, `{"id": "`+id+`", "name": "Test", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}, "capabilities": [`+capabilities+`]}`)
		}
		call := func(plugin, method string, args ...string) (json.RawMessage, error) {
			raw := make([]json.RawMessage, len(args))
			for i, arg := range args {
				raw[i] = json.RawMessage(arg)
			}
			return srv.CoreAPI().Call(identity.WithCaller(ctx, identity.Plugin(plugin)), method, raw)
		}

		for method, args := range map[string][]string{
			"tools.plugins": nil,
			"tools.approve": {`"claude-code"`, `"stack_up"`, `"interrupting"`, `""`},
			"tools.call":    {`"claude-code"`, `"job_list"`, `{}`},
			"tools.audit":   {`10`},
		} {
			var refused *rpc.Error
			if _, err := call("lists", method, args...); !errors.As(err, &refused) || refused.Code != rpc.CodeNotAllowed {
				ginkgo.Fail(fmt.Sprintf("%s without the capability got %v, want code %d", method, err, rpc.CodeNotAllowed))
			}
		}
		if out, err := call("serves", "tools.call", `"claude-code"`, `"job_list"`, `{}`); err != nil || string(out) != "[]" {
			ginkgo.Fail(fmt.Sprintf("a plugin with the capability got %s, %v", out, err))
		}
		Expect(call("serves", "tools.approve", `"claude-code"`, `"stack_up"`, `"read"`, `""`)).Error().To(MatchError(ContainSubstring("reversible or interrupting")))
		Expect(call("serves", "tools.call", `""`, `"job_list"`, `{}`)).Error().To(HaveOccurred(), "a call for no agent was accepted")
	})
})
