package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeCore answers forwarded calls and records who made them.
type fakeCore struct {
	users   []string
	results map[string]any
	err     error
}

func (*fakeCore) Call(context.Context, string, any, ...any) error {
	panic("unexpected call as plugin")
}

func (f *fakeCore) Forward(_ context.Context, user, method string, _ []json.RawMessage) (json.RawMessage, error) {
	f.users = append(f.users, user)
	if f.err != nil {
		return nil, f.err
	}
	return json.Marshal(f.results[method])
}

func testWeb(core forwarder) *httptest.Server {
	static := fstest.MapFS{"index.html": {Data: []byte("the app")}}
	w := newWeb(core, static, ownerSettings)
	return httptest.NewServer(w.handler(w.localUser))
}

func dial(t testing.TB, srv *httptest.Server, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/rpc"
	return websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
}

func ownerSettings() settings {
	return settings{Roles: webaccess.Roles{Admins: []string{owner}}}
}

type statsCore struct{ watches chan string }

func (s statsCore) Call(_ context.Context, method string, _ any, args ...any) error {
	if method == "stats.watch" && len(args) == 1 && args[0] == false {
		s.watches <- "unsubscribed as plugin"
	}
	return nil
}

func (s statsCore) Forward(_ context.Context, _, method string, args []json.RawMessage) (json.RawMessage, error) {
	if method == "StatsService.Watch" {
		s.watches <- string(args[0])
	}
	return nil, nil
}

var _ = ginkgo.Describe("Web server", func() {
	ginkgo.It("closes active browser connections when the host disconnects", func(ctx ginkgo.SpecContext) {
		w := newWeb(&fakeCore{}, fstest.MapFS{}, ownerSettings)
		host, stop := context.WithCancel(ctx)
		defer stop()
		listener, err := (&net.ListenConfig{}).Listen(host, "tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		w.serve(host, listener, w.handler(w.localUser))
		conn, _, err := websocket.Dial(ctx, "ws://"+listener.Addr().String()+"/rpc", nil)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = conn.CloseNow() }()

		stop()
		w.servers.Wait()
		_, _, err = conn.Read(ctx)
		Expect(err).To(HaveOccurred())
		Expect(ctx.Err()).NotTo(HaveOccurred())
	}, ginkgo.SpecTimeout(5*time.Second))

	ginkgo.It("rejects remote requests without an identity", func() {
		w := newWeb(&fakeCore{}, fstest.MapFS{}, ownerSettings)
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "192.168.1.9:4000"
		rec := httptest.NewRecorder()
		w.handler(w.localUser).ServeHTTP(rec, r)
		Expect(rec.Code).To(Equal(http.StatusForbidden))
	})

	ginkgo.It("serves the app to the owner", func() {
		srv := testWeb(&fakeCore{})
		defer srv.Close()
		resp, err := http.Get(srv.URL + "/")
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || string(body) != "the app" {
			ginkgo.Fail(fmt.Sprintf("%d %q", resp.StatusCode, body))
		}
	})

	ginkgo.It("shows the access page only for browser navigation", func() {
		w := newWeb(&fakeCore{}, fstest.MapFS{}, func() settings { return settings{} })
		handler := w.handler(w.localUser)
		for _, path := range []string{"/?display=1", "/access.json", "/rpc", "/plugins/web/0/example.js"} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr = "127.0.0.1:4000"
			r.Header.Set("Accept", "text/html")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			Expect(rec.Code).To(Equal(http.StatusForbidden))
			Expect(rec.Header().Get("Cache-Control")).To(Equal("no-store"))
			page := strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") && strings.Contains(rec.Body.String(), "Try again")
			Expect(page).To(Equal((r.URL.Path == "/")))
		}
	})

	ginkgo.It("rejects cross-site writes", func() {
		srv := testWeb(&fakeCore{})
		defer srv.Close()
		for origin, want := range map[string]int{
			"https://evil.example": http.StatusForbidden,
			srv.URL:                http.StatusMethodNotAllowed, // the app's own page gets through to the route
		} {
			req, _ := http.NewRequest("POST", srv.URL+"/", nil)
			req.Header.Set("Origin", origin)
			resp, err := http.DefaultClient.Do(req)
			Expect(err).NotTo(HaveOccurred())
			_ = resp.Body.Close()
			Expect(resp.StatusCode).To(Equal(want))
		}
	})

	ginkgo.It("rejects cross-site WebSockets", func() {
		t := ginkgo.GinkgoTB()
		srv := testWeb(&fakeCore{})
		defer srv.Close()
		if _, resp, err := dial(t, srv, "https://evil.example"); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			ginkgo.Fail(fmt.Sprintf("dial from another site: %v, %v", resp, err))
		}
	})

	ginkgo.It("forwards calls as the WebSocket user and delivers events", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		core := &fakeCore{results: map[string]any{"StackService.List": []string{"api"}}}
		static := fstest.MapFS{}
		w := newWeb(core, static, ownerSettings)
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()
		conn, _, err := dial(t, srv, srv.URL)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = conn.CloseNow() }()

		Expect(wsjson.Write(ctx, conn, map[string]any{"jsonrpc": "2.0", "id": 7, "method": "StackService.List", "params": []any{}})).To(Succeed())
		var got struct {
			ID     uint64
			Result []string
		}
		if err := wsjson.Read(ctx, conn, &got); err != nil || got.ID != 7 || len(got.Result) != 1 || got.Result[0] != "api" {
			ginkgo.Fail(fmt.Sprintf("reply %+v, %v", got, err))
		}
		Expect(core.users).To(HaveLen(1))
		Expect(core.users[0]).To(Equal(owner))

		core.err = &pluginsdk.RPCError{Code: pluginsdk.CodeNotAllowed, Message: "no"}
		_ = wsjson.Write(ctx, conn, map[string]any{"jsonrpc": "2.0", "id": 8, "method": "StackService.Up", "params": []any{}})
		var failed struct {
			ID    uint64
			Error pluginsdk.RPCError
		}
		if err := wsjson.Read(ctx, conn, &failed); err != nil || failed.ID != 8 || failed.Error.Code != pluginsdk.CodeNotAllowed || failed.Error.Message != "no" {
			ginkgo.Fail(fmt.Sprintf("error reply %+v, %v", failed, err))
		}

		w.broadcast("jobs.changed", json.RawMessage(`{"n":1}`))
		var event struct {
			Method string
			Params struct {
				Name string
				Data map[string]int
			}
		}
		if err := wsjson.Read(ctx, conn, &event); err != nil || event.Method != "event" || event.Params.Name != "jobs.changed" || event.Params.Data["n"] != 1 {
			ginkgo.Fail(fmt.Sprintf("event %+v, %v", event, err))
		}
	})

	ginkgo.It("verifies plugin chunk hashes before serving them", func() {
		code := []byte("export default 1")
		sum := sha256.Sum256(code)
		hash := hex.EncodeToString(sum[:])
		core := &fakeCore{results: map[string]any{
			"PluginService.Bundle": map[string]string{"Badge.js": hash, "Bad.js": hash},
			"PluginService.Chunk":  code,
		}}
		srv := testWeb(core)
		defer srv.Close()

		get := func(name string) (int, string, string) {
			resp, err := http.Get(srv.URL + "/plugins/hello/0.1.0/" + name)
			Expect(err).NotTo(HaveOccurred())
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
		}
		if status, typ, body := get("Badge.js"); status != 200 || body != string(code) || !strings.Contains(typ, "javascript") {
			ginkgo.Fail(fmt.Sprintf("Badge.js: %d %q %q", status, typ, body))
		}
		if status, _, _ := get("Unlisted.js"); status != http.StatusNotFound {
			ginkgo.Fail(fmt.Sprintf("an unlisted chunk: %d", status))
		}
		core.results["PluginService.Chunk"] = []byte("tampered")
		if status, _, _ := get("Bad.js"); status != http.StatusBadGateway {
			ginkgo.Fail(fmt.Sprintf("a chunk that does not match its hash: %d", status))
		}
	})

	ginkgo.Context("notifies an open browser about access changes", func() {
		for name, change := range map[string]func(*settings){
			"becomes viewer": func(s *settings) { s.Admins = nil; s.Viewers = []string{owner} },
			"loses access":   func(s *settings) { s.Admins = nil },
			"dashboard only": func(s *settings) { s.DashboardOnly = true },
		} {
			ginkgo.It(name, func(specCtx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				var active atomic.Value
				active.Store(ownerSettings())
				w := newWeb(&fakeCore{}, fstest.MapFS{}, func() settings { return active.Load().(settings) })
				srv := httptest.NewServer(w.handler(w.localUser))
				defer srv.Close()
				conn, _, err := dial(t, srv, srv.URL)
				Expect(err).NotTo(HaveOccurred())
				defer func() { _ = conn.CloseNow() }()
				ctx, cancel := context.WithTimeout(specCtx, 3*time.Second)
				defer cancel()
				cfg := ownerSettings()
				cfg.Viewers = []string{"someone else"}
				active.Store(cfg)
				w.refreshAccess()
				Expect(wsjson.Write(ctx, conn, request{ID: new(uint64), Method: "JobService.List"})).To(Succeed())
				var response reply
				Expect(wsjson.Read(ctx, conn, &response)).To(Succeed())
				change(&cfg)
				active.Store(cfg)
				w.refreshAccess()
				if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != accessChanged {
					ginkgo.Fail(fmt.Sprintf("expected access change signal, got %v", err))
				}
			})
		}
	})

	ginkgo.It("limits events to current role holders", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		var granted atomic.Bool
		w := newWeb(&fakeCore{}, fstest.MapFS{}, func() settings {
			if granted.Load() {
				return settings{Roles: webaccess.Roles{Viewers: []string{owner}}}
			}
			return settings{}
		})
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()
		if _, resp, err := dial(t, srv, srv.URL); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			ginkgo.Fail(fmt.Sprintf("unassigned user: %v, %v", resp, err))
		}

		granted.Store(true)
		conn, _, err := dial(t, srv, srv.URL)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = conn.CloseNow() }()
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		// A round trip ensures the connection is registered before broadcasting.
		Expect(wsjson.Write(ctx, conn, request{ID: new(uint64), Method: "JobService.List"})).To(Succeed())
		var response reply
		Expect(wsjson.Read(ctx, conn, &response)).To(Succeed())
		for _, event := range []string{"t3.signin", "agents.login", "new.unreviewed", "deploy.phase", "mcp.audit", "mcp.actions", "job:update"} {
			w.broadcast(event, json.RawMessage(`{}`))
		}
		for _, want := range []string{"deploy.phase", "mcp.audit", "mcp.actions", "job:update"} {
			var event struct{ Params struct{ Name string } }
			if err := wsjson.Read(ctx, conn, &event); err != nil || event.Params.Name != want {
				ginkgo.Fail(fmt.Sprintf("expected %s, got %+v, %v", want, event, err))
			}
		}
		granted.Store(false)
		w.broadcast("job:update", json.RawMessage(`{}`))
		if _, data, err := conn.Read(ctx); err == nil || ctx.Err() != nil {
			ginkgo.Fail(fmt.Sprintf("expected a closed stream after revocation, got %s, %v", data, err))
		}
	})

	ginkgo.It("shares stats subscriptions across browsers", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		core := statsCore{make(chan string, 4)}
		srv := testWeb(core)
		defer srv.Close()
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		open := func() *websocket.Conn {
			c, _, err := dial(t, srv, srv.URL)
			Expect(err).NotTo(HaveOccurred())
			ginkgo.DeferCleanup(func() { _ = c.CloseNow() })
			return c
		}
		expect := func(want string) {
			t.Helper()
			select {
			case got := <-core.watches:
				Expect(got).To(Equal(want))
			case <-ctx.Done():
				ginkgo.Fail("no change to stats subscription")
			}
		}
		watch := func(c *websocket.Conn, on bool) {
			t.Helper()
			Expect(wsjson.Write(ctx, c, map[string]any{"id": 1, "method": "StatsService.Watch", "params": []bool{on}})).To(Succeed())
			expect("true")
		}
		a, b := open(), open()
		watch(a, true)
		watch(b, true)
		watch(a, false)
		_ = b.CloseNow()
		expect("unsubscribed as plugin")
	})

	ginkgo.It("returns forbidden for denied chunks", func() {
		srv := testWeb(&fakeCore{err: &pluginsdk.RPCError{Code: pluginsdk.CodeNotAllowed, Message: "dashboard only"}})
		defer srv.Close()
		resp, err := http.Get(srv.URL + "/plugins/hello/0.1.0/Badge.js")
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		Expect(resp.StatusCode).To(Equal(http.StatusForbidden))
	})

	ginkgo.Context("checks the current proxy identity on WebSocket calls", func() {
		for _, tc := range []struct {
			name                 string
			oldHeader, newHeader string
		}{
			{"the local owner now needs a proxy", "", "X-User"},
			{"the proxy header changed", "X-User", "X-Identity"},
			{"the proxy is no longer trusted", "X-User", ""},
		} {
			ginkgo.It(tc.name, func(specCtx ginkgo.SpecContext) {
				config := func(header string) settings {
					cfg := ownerSettings()
					if header != "" {
						cfg.TrustedProxies = []string{"127.0.0.1"}
						cfg.UserHeader = header
					}
					return cfg
				}
				var active atomic.Value
				active.Store(config(tc.oldHeader))
				w := newWeb(&fakeCore{}, fstest.MapFS{}, func() settings { return active.Load().(settings) })
				srv := httptest.NewServer(w.handler(w.localUser))
				defer srv.Close()
				ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
				defer cancel()
				headers := http.Header{}
				if tc.oldHeader != "" {
					headers.Set(tc.oldHeader, owner)
				}
				conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/rpc", &websocket.DialOptions{HTTPHeader: headers})
				Expect(err).NotTo(HaveOccurred())
				defer func() { _ = conn.CloseNow() }()
				Expect(wsjson.Write(ctx, conn, request{ID: new(uint64), Method: "JobService.List"})).To(Succeed())
				var response reply
				Expect(wsjson.Read(ctx, conn, &response)).To(Succeed())
				active.Store(config(tc.newHeader))
				w.refreshAccess()
				if _, data, err := conn.Read(ctx); err == nil || ctx.Err() != nil {
					ginkgo.Fail(fmt.Sprintf("expected a closed stream after the proxy changed, got %s, %v", data, err))
				}
			})
		}
	})
})
