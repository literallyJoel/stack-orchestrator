package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// recordingCore records every call that reaches the core.
type recordingCore struct {
	fakeCore
	mu      sync.Mutex
	methods []string
}

func (r *recordingCore) Forward(_ context.Context, _, method string, _ []json.RawMessage) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.methods = append(r.methods, method)
	return json.RawMessage(`null`), nil
}

func (r *recordingCore) called() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.methods...)
}

// adminSettings are the owner's, an admin, with dashboardOnly as given.
func adminSettings(dashboardOnly bool) func() settings {
	return func() settings {
		return settings{Roles: webaccess.Roles{Admins: []string{owner}}, DashboardOnly: dashboardOnly}
	}
}

func callOver(t testing.TB, srv *httptest.Server, id uint64, method string) reply {
	t.Helper()
	conn, _, err := dial(t, srv, srv.URL)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = conn.CloseNow() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	Expect(wsjson.Write(ctx, conn, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": []any{}})).To(Succeed())
	var got reply
	Expect(wsjson.Read(ctx, conn, &got)).To(Succeed())
	return got
}

var _ = ginkgo.Describe("Dashboard-only web access", func() {
	ginkgo.It("rejects calls outside the dashboard", func() {
		t := ginkgo.GinkgoTB()
		core := &recordingCore{}
		w := newWeb(core, fstest.MapFS{}, adminSettings(true))
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()

		// The owner is an admin, who may do anything in the full app.
		for _, method := range []string{
			"StackService.Up", "SettingsService.Get", "SettingsService.SaveStack", "FilesService.List", "JobService.Output",
			"JobService.Cancel", "PluginService.SetSettings", "PluginService.Settings", "ServerService.Stop", "ServerService.Info",
			"ApprovalService.Decide", "OverlayService.List", "WorkspaceService.Inventory", "NoService.Method", "deploy",
		} {
			got := callOver(t, srv, 1, method)
			Expect(got.Error).NotTo(BeNil())
			Expect(got.Error.Code).To(Equal(pluginsdk.CodeNotAllowed))
		}
		Expect(core.called()).To(BeEmpty())
	})

	ginkgo.It("allows calls required by the dashboard", func() {
		t := ginkgo.GinkgoTB()
		core := &recordingCore{}
		w := newWeb(core, fstest.MapFS{}, adminSettings(true))
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()

		// A plugin's method goes to the core, which knows if a card may call it.
		methods := append([]string{"deploy.Status", "deploy.Rollback", "my-plugin.Peek"}, webaccess.DashboardMethods...)
		for i, method := range methods {
			got := callOver(t, srv, uint64(i+1), method)
			Expect(got.Error).To(BeNil())
		}
		Expect(core.called()).To(HaveLen(len(methods)))
	})

	ginkgo.It("preserves the full app when unrestricted", func() {
		t := ginkgo.GinkgoTB()
		core := &recordingCore{}
		w := newWeb(core, fstest.MapFS{}, adminSettings(false))
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()
		for i, method := range []string{"StackService.Up", "SettingsService.Get", "JobService.Output", "FilesService.List"} {
			Expect(callOver(t, srv, uint64(i+1), method).Error).To(BeNil())
		}
		Expect(core.called()).To(HaveLen(4))
	})

	ginkgo.It("filters unrelated events", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		w := newWeb(&recordingCore{}, fstest.MapFS{}, adminSettings(true))
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()
		conn, _, err := dial(t, srv, srv.URL)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = conn.CloseNow() }()
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		// A round trip ensures the connection is registered before broadcasting.
		Expect(wsjson.Write(ctx, conn, request{ID: new(uint64), Method: "JobService.List"})).To(Succeed())
		var response reply
		Expect(wsjson.Read(ctx, conn, &response)).To(Succeed())
		// An admin gets all of these in the full app. Only the dashboard's pass.
		for _, event := range []string{"job:output", "config:changed", "mcp:audit", "t3.signin", "stats.sample", "plugin.state", "job:update", "deploy.phase", "activity.item"} {
			w.broadcast(event, json.RawMessage(`{}`))
		}
		for _, want := range []string{"stats.sample", "job:update", "deploy.phase", "activity.item"} {
			var event struct{ Params struct{ Name string } }
			if err := wsjson.Read(ctx, conn, &event); err != nil || event.Params.Name != want {
				ginkgo.Fail(fmt.Sprintf("expected %s, got %+v, %v", want, event, err))
			}
		}
	})

	ginkgo.It("serves only the app and its chunks", func() {
		core := &recordingCore{}
		w := newWeb(core, fstest.MapFS{"index.html": {Data: []byte("the app")}}, adminSettings(true))
		srv := httptest.NewServer(w.handler(w.localUser))
		defer srv.Close()
		// A chunk is read through PluginService.Bundle, which the dashboard may call.
		// Nothing else of the core is reachable by HTTP: no other route forwards.
		// The chunk's call returns null, so the plugin has no such chunk: 404. A plain
		// GET of the event stream is not a WebSocket upgrade: 426.
		routes := map[string]int{"/": 200, "/rpc": 426, "/plugins/hello/0.1.0/Badge.js": 404, "/settings": 404, "/api/stacks": 404}
		for path, want := range routes {
			resp, err := http.Get(srv.URL + path)
			Expect(err).NotTo(HaveOccurred())
			_ = resp.Body.Close()
			Expect(resp.StatusCode).To(Equal(want))
		}
		if called := core.called(); len(called) != 1 || called[0] != "PluginService.Bundle" {
			ginkgo.Fail(fmt.Sprintf("the core got %v", called))
		}
	})

	ginkgo.It("reports the access mode to the app", func() {
		for _, only := range []bool{true, false} {
			w := newWeb(&recordingCore{}, fstest.MapFS{}, adminSettings(only))
			srv := httptest.NewServer(w.handler(w.localUser))
			resp, err := http.Get(srv.URL + "/access.json")
			Expect(err).NotTo(HaveOccurred())
			var got struct{ DashboardOnly bool }
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err := json.Unmarshal(body, &got); err != nil || got.DashboardOnly != only || resp.StatusCode != 200 {
				ginkgo.Fail(fmt.Sprintf("dashboardOnly %v: %d %s, %v", only, resp.StatusCode, body, err))
			}
			srv.Close()
		}
	})

	ginkgo.It("requires a user with a role", func() {
		w := newWeb(&recordingCore{}, fstest.MapFS{}, func() settings { return settings{} })
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/access.json", nil)
		r.RemoteAddr = "127.0.0.1:4000"
		w.handler(w.localUser).ServeHTTP(rec, r)
		Expect(rec.Code).To(Equal(http.StatusForbidden))
	})
})
