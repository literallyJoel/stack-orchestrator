package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// recorder stands in for the core: it answers the user's approval prompts and
// runs tools, noting what it was asked.
type recorder struct {
	answer bool
	mu     sync.Mutex
	asked  []string // "client tool summary"
	ran    []string // "client tool"
	result json.RawMessage
}

func (r *recorder) approve(_ context.Context, client string, t Tool, summary string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, client+" "+t.Name+" "+summary)
	return r.answer
}

func (r *recorder) call(_ context.Context, client, tool string, _ map[string]any) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ran = append(r.ran, client+" "+tool)
	if r.result != nil {
		return r.result, nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func tools(ts ...Tool) func() []Tool { return func() []Tool { return ts } }

var (
	readThing   = Tool{Name: "read_thing", Badge: Read, Schema: map[string]any{"type": "object"}}
	switchThing = Tool{Name: "switch_thing", Badge: Interrupting, AskFirst: true, Schema: map[string]any{"type": "object"}}
)

func newTestServer(t testing.TB, r *recorder, ts ...Tool) *httptest.Server {
	t.Helper()
	srv := &Server{Tools: tools(ts...), Approve: r.approve, Call: r.call}
	server := httptest.NewServer(HTTPHandler("good-token", srv.Dispatch, srv.Stream))
	t.Cleanup(server.Close)
	return server
}

func rpc(t testing.TB, url, token, body string, session string) (int, map[string]any, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url+"/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(bytes.TrimSpace(b)) > 0 {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		Expect(d.Decode(&out)).To(Succeed())
	}
	return resp.StatusCode, out, resp.Header
}

var _ = ginkgo.Describe("MCP server", func() {
	ginkgo.It("rejects requests without a token", func() {
		t := ginkgo.GinkgoTB()
		ts := newTestServer(t, &recorder{})
		code, _, _ := rpc(t, ts.URL, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "")
		Expect(code).To(Equal(http.StatusUnauthorized))
		code, _, _ = rpc(t, ts.URL, "wrong", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "")
		Expect(code).To(Equal(http.StatusUnauthorized))
	})

	ginkgo.It("runs reads as the connected client without a prompt", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{}
		ts := newTestServer(t, r, readThing)
		_, out, hdr := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"claude-code"}}}`, "")
		sid := hdr.Get("Mcp-Session-Id")
		Expect(sid).NotTo(BeEmpty())
		m, err := manifest.Load("..")
		Expect(err).NotTo(HaveOccurred())
		Expect(out["result"]).To(HaveKeyWithValue("serverInfo", HaveKeyWithValue("version", m.Version)))
		_, out, _ = rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_thing","arguments":{}}}`, sid)
		result := out["result"].(map[string]any)
		Expect(result["isError"]).To(BeNil())
		Expect(result["structuredContent"].(map[string]any)["ok"]).To(BeTrue())
		Expect(r.asked).To(BeEmpty())
		Expect(r.ran).To(HaveLen(1))
		Expect(r.ran[0]).To(Equal("claude-code read_thing"))
	})

	ginkgo.It("isolates sessions across servers and invalidates deleted sessions", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		r := &recorder{}
		first := newTestServer(t, r, readThing)
		second := newTestServer(t, r, readThing)
		_, _, hdr := rpc(t, first.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`, "")
		id := hdr.Get("Mcp-Session-Id")
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		checkStale := func(url string) {
			t.Helper()
			status, _, _ := rpc(t, url, "good-token", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_thing"}}`, id)
			Expect(status).To(Equal(http.StatusNotFound))
			Expect(len(r.ran)).To(BeNumerically("<=", 0))
		}
		checkStale(second.URL)

		request := func(method string) *http.Response {
			t.Helper()
			req, err := http.NewRequestWithContext(ctx, method, first.URL+"/mcp", nil)
			Expect(err).NotTo(HaveOccurred())
			req.Header.Set("Mcp-Session-Id", id)
			req.Header.Set("Authorization", "Bearer good-token")
			resp, err := http.DefaultClient.Do(req)
			Expect(err).NotTo(HaveOccurred())
			ginkgo.DeferCleanup(func() { _ = resp.Body.Close() })
			return resp
		}
		stream := request(http.MethodGet)
		Expect(stream.StatusCode).To(Equal(http.StatusOK))
		Expect(request(http.MethodDelete).StatusCode).To(Equal(http.StatusNoContent))
		if _, err := stream.Body.Read(make([]byte, 1)); err != io.EOF {
			ginkgo.Fail(fmt.Sprintf("session stream should close on DELETE, got %v", err))
		}
		checkStale(first.URL)
		Expect(request(http.MethodGet).StatusCode).To(Equal(http.StatusNotFound))
	})

	ginkgo.It("expires abandoned sessions before active ones", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		s := &Server{}
		dispatch := func(body, id string) Response {
			t.Helper()
			resp, err := s.Dispatch(ctx, Request{Body: body, Session: id})
			Expect(err).NotTo(HaveOccurred())
			return resp
		}
		const init = `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
		const ping = `{"jsonrpc":"2.0","id":2,"method":"ping"}`
		active := dispatch(init, "").Session
		abandoned := dispatch(init, "").Session
		for range maxSessions {
			dispatch(init, "")
			Expect(dispatch(ping, active).Status).To(Equal(http.StatusOK), "the active client lost its session")
		}
		Expect(dispatch(ping, abandoned).Status).To(Equal(http.StatusNotFound), "the abandoned session was kept")
	})

	ginkgo.It("waits for approval with a tool summary", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{answer: true}
		ts := newTestServer(t, r, switchThing)
		_, out, _ := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"switch_thing","arguments":{"id":"overlay-a","token":"hunter2"}}}`, "")
		Expect(r.asked).To(HaveLen(1))
		Expect(r.asked[0]).To(Equal(`agent switch_thing id: "overlay-a", token: [redacted]`))
		Expect(r.ran).To(HaveLen(1))
		Expect(out["result"].(map[string]any)["isError"]).To(BeNil())
	})

	ginkgo.It("leaves state unchanged when declined", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{answer: false}
		ts := newTestServer(t, r, switchThing)
		_, out, _ := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"switch_thing","arguments":{"id":"overlay-a"}}}`, "")
		Expect(r.ran).To(BeEmpty(), "declined call ran")
		result := out["result"].(map[string]any)
		Expect(result["isError"]).To(BeTrue())
		Expect(result["content"].([]any)[0].(map[string]any)["text"].(string)).To(ContainSubstring("not approved"))
	})

	ginkgo.It("returns a readable error for unknown tools", func() {
		t := ginkgo.GinkgoTB()
		ts := newTestServer(t, &recorder{})
		_, out, _ := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nope","arguments":{}}}`, "")
		Expect(out["result"].(map[string]any)["isError"]).To(BeTrue())
	})

	ginkgo.It("shows the permission badge for each tool", func() {
		t := ginkgo.GinkgoTB()
		ts := newTestServer(t, &recorder{}, readThing, switchThing)
		_, out, _ := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "")
		badges := map[string]string{}
		for _, tool := range out["result"].(map[string]any)["tools"].([]any) {
			tl := tool.(map[string]any)
			badges[tl["name"].(string)] = tl["description"].(string)
		}
		Expect(badges["switch_thing"]).To(HaveSuffix("[interrupting]"))
		Expect(badges["read_thing"]).To(HaveSuffix("[read]"))
	})

	ginkgo.It("returns text for every result and structured data only for objects", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{result: json.RawMessage(`["a","b"]`)}
		ts := newTestServer(t, r, readThing)
		call := func() map[string]any {
			_, out, _ := rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_thing"}}`, "")
			return out["result"].(map[string]any)
		}
		list := call()
		if _, ok := list["structuredContent"]; ok {
			ginkgo.Fail("a list was sent as structured content")
		}
		Expect(list["content"].([]any)[0].(map[string]any)["text"].(string)).To(ContainSubstring(`"a"`))

		r.result = json.RawMessage(`{"id":9007199254740993}`)
		if obj, ok := call()["structuredContent"].(map[string]any); !ok || obj["id"] != json.Number("9007199254740993") {
			ginkgo.Fail(fmt.Sprintf("structured result lost the ID: %v", obj))
		}
	})

	ginkgo.It("uses the confirmation policy to decide when to ask", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{answer: true}
		srv := &Server{
			Approve: r.approve,
			Call:    r.call,
			Confirm: func(t Tool) bool { return t.Name == "reversible_thing" },
			Tools: tools(
				Tool{Name: "reversible_thing", Badge: Reversible, Schema: map[string]any{"type": "object"}},
				Tool{Name: "interrupting_thing", Badge: Interrupting, AskFirst: true, Schema: map[string]any{"type": "object"}}),
		}
		ts := httptest.NewServer(HTTPHandler("good-token", srv.Dispatch, srv.Stream))
		defer ts.Close()
		rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"reversible_thing","arguments":{}}}`, "")
		rpc(t, ts.URL, "good-token", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"interrupting_thing","arguments":{}}}`, "")
		Expect(r.asked).To(HaveLen(1))
		Expect(r.asked[0]).To(HavePrefix("agent reversible_thing"))
	})

	ginkgo.It("advertises notifications only with a stream", func() {
		srv := &Server{Tools: tools(readThing)}
		for _, tc := range []struct {
			name   string
			stream http.HandlerFunc
			want   bool
		}{
			{"direct", srv.Stream, true},
			{"relay", nil, false},
		} {
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
			req.Header.Set("Authorization", "Bearer good-token")
			w := httptest.NewRecorder()
			HTTPHandler("good-token", srv.Dispatch, tc.stream).ServeHTTP(w, req)
			var init struct {
				Result struct {
					Capabilities struct {
						Tools *struct{ ListChanged bool }
					}
				}
			}
			Expect(json.Unmarshal(w.Body.Bytes(), &init)).To(Succeed())
			if tools := init.Result.Capabilities.Tools; tools == nil || tools.ListChanged != tc.want {
				ginkgo.Fail(fmt.Sprintf("%s: want listChanged=%v, got %s", tc.name, tc.want, w.Body))
			}
		}
	})

	// An agent that keeps GET /mcp open is told when the tools change, so it can
	// list them again without reconnecting.
	ginkgo.It("notifies agents when tools change", func(ctx ginkgo.SpecContext) {
		srv := &Server{Tools: tools(readThing)}
		ts := httptest.NewServer(HTTPHandler("good-token", srv.Dispatch, srv.Stream))
		ginkgo.DeferCleanup(ts.Close)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp", nil)
		req.Header.Set("Authorization", "Bearer good-token")
		resp, err := http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		Expect(resp.Header.Get("Content-Type")).To(Equal("text/event-stream"))
		srv.ToolsChanged()
		line, err := bufio.NewReader(resp.Body).ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		Expect(line).To(Equal("data: " + toolsChanged + "\n"))
	})

	ginkgo.It("includes every review target without exposing secrets", func() {
		t := ginkgo.GinkgoTB()
		r := &recorder{}
		ts := newTestServer(t, r, switchThing)
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"switch_thing","arguments":{"targets":[{"name":"` + strings.Repeat("界", 100) + `"},{"name":"last","token":"private","env":{"HOST":"hidden"}}]}}}`
		_, _, _ = rpc(t, ts.URL, "good-token", body, "")
		Expect(r.asked).To(HaveLen(1))
		Expect(r.asked[0]).To(ContainSubstring("last"))
		Expect(r.asked[0]).To(ContainSubstring("HOST"))
		Expect(r.asked[0]).NotTo(ContainSubstring("private"))
		Expect(r.asked[0]).NotTo(ContainSubstring("hidden"))
	})
})
