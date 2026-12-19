package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/chunk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
)

// forwarder makes calls to the core as a web user or as the plugin itself.
type forwarder interface {
	Call(ctx context.Context, method string, result any, args ...any) error
	Forward(ctx context.Context, user, method string, args []json.RawMessage) (json.RawMessage, error)
}

// web serves the app to browsers and forwards their calls to the core.
type web struct {
	core     forwarder
	static   fs.FS // the app shell, built with `npm run build:web`
	settings func() settings
	servers  sync.WaitGroup

	mu    sync.Mutex
	conns map[*websocket.Conn]session

	statsMu  sync.Mutex
	watching map[*websocket.Conn]bool
}

// writeTimeout is how long a browser may take to accept an event or a reply.
const writeTimeout = 5 * time.Second

func newWeb(core forwarder, static fs.FS, current func() settings) *web {
	return &web{core: core, static: static, settings: current, conns: map[*websocket.Conn]session{}, watching: map[*websocket.Conn]bool{}}
}

// identifier says who a request is from, or why it cannot. Each listener has
// its own, since what can be trusted about a request depends on how it arrived.
type identifier func(*http.Request) (identity, error)

func (w *web) handler(identify identifier) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /rpc", w.asUser(identify, w.serveRPC))
	mux.Handle("GET /access.json", w.asUser(identify, w.serveAccess))
	mux.Handle("GET /plugins/{id}/{version}/{name}", w.asUser(identify, w.serveChunk))
	mux.Handle("GET /", w.asUser(identify, func(rw http.ResponseWriter, r *http.Request, _ identity) {
		http.FileServerFS(w.static).ServeHTTP(rw, r)
	}))
	// A browser makes a cross-origin write only for a page that is not ours;
	// the WebSocket upgrade, a GET, checks its Origin in serveRPC.
	return http.NewCrossOriginProtection().Handler(mux)
}

// asUser checks the role before serving any asset or opening an event stream.
// The core separately checks every RPC against its own copy of the settings.
func (w *web) asUser(identify identifier, next func(http.ResponseWriter, *http.Request, identity)) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		user, err := identify(r)
		if err != nil {
			refuse(rw, r, err.Error())
			return
		}
		if w.settings().role(user) == "" {
			refuse(rw, r, "No web access for this user")
			return
		}
		next(rw, r, user)
	})
}

// The application and its assets require a role, so this page stands alone.
//
//go:embed denied.html
var deniedPage []byte

func refuse(rw http.ResponseWriter, r *http.Request, message string) {
	rw.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/" || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Error(rw, message, http.StatusForbidden)
		return
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.WriteHeader(http.StatusForbidden)
	_, _ = rw.Write(deniedPage)
}

// serveAccess tells the browser app what it is to show: only the dashboard, or
// the whole app. The app reads it before it draws anything. It is only a hint
// for the interface; permit and the core are what refuse calls.
func (w *web) serveAccess(rw http.ResponseWriter, _ *http.Request, _ identity) {
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(rw).Encode(map[string]bool{"dashboardOnly": w.settings().DashboardOnly})
}

// permit refuses a call the browsers of dashboard-only mode may not make,
// whoever the user is. A plugin's own method, <id>.<Method>, passes: only the
// core knows the manifests that say which of them a dashboard card may call,
// and it refuses the rest.
func (w *web) permit(method string) error {
	if !w.settings().DashboardOnly || webaccess.DashboardMethod(method) || webaccess.IsPluginMethod(method) {
		return nil
	}
	return &pluginsdk.RPCError{Code: pluginsdk.CodeNotAllowed, Message: "Browsers get only the dashboard, so " + method + " may not be called"}
}

// serveChunk serves a plugin's UI chunk as the desktop app does: the server
// lists its SHA-256, which the chunk must match. The version in the URL only
// makes the browser load a new version's modules.
func (w *web) serveChunk(rw http.ResponseWriter, r *http.Request, user identity) {
	id, name := r.PathValue("id"), r.PathValue("name")
	data, err := w.chunk(r.Context(), user.name, id, name)
	if e, ok := errors.AsType[*pluginsdk.RPCError](err); ok && e.Code == pluginsdk.CodeNotAllowed {
		http.Error(rw, e.Message, http.StatusForbidden)
		return
	}
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(rw, r)
		return
	}
	if err != nil {
		slog.Error("A plugin's chunk could not be loaded", "plugin", id, "chunk", name, "err", err)
		http.Error(rw, err.Error(), http.StatusBadGateway)
		return
	}
	rw.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	rw.Header().Set("Cache-Control", "no-cache")
	_, _ = rw.Write(data) // #nosec G705 -- A plugin chunk checked against its SHA-256, served as its type.
}

func (w *web) chunk(ctx context.Context, user, id, name string) ([]byte, error) {
	var chunks map[string]string
	if err := w.call(ctx, user, &chunks, "PluginService.Bundle", id); err != nil {
		return nil, err
	}
	hash, err := chunk.Resolve(chunks, name)
	if err != nil {
		return nil, err
	}
	var data []byte
	if err := w.call(ctx, user, &data, "PluginService.Chunk", id, hash); err != nil {
		return nil, err
	}
	return data, chunk.Verify(hash, data)
}

// call makes a call for the user and decodes its result into result.
func (w *web) call(ctx context.Context, user string, result any, method string, args ...any) error {
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			return err
		}
		raw[i] = b
	}
	if err := w.permit(method); err != nil {
		return err
	}
	out, err := w.core.Forward(ctx, user, method, raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

// request is a call from the browser, as internal/rpc's clients send it.
type request struct {
	ID     *uint64           `json:"id"`
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}

type reply struct {
	JSONRPC string              `json:"jsonrpc"`
	ID      uint64              `json:"id"`
	Result  json.RawMessage     `json:"result,omitempty"`
	Error   *pluginsdk.RPCError `json:"error,omitempty"`
}

// serveRPC carries one browser's calls and the core's events over a
// WebSocket. Accept refuses an Origin that is not the page's own host, which
// keeps another site's page in the user's browser from using their session.
func (w *web) serveRPC(rw http.ResponseWriter, r *http.Request, user identity) {
	conn, err := websocket.Accept(rw, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	client := session{user, w.settings().access(user)}
	w.mu.Lock()
	w.conns[conn] = client
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.conns, conn)
		w.mu.Unlock()
	}()

	// A settings change can land between identification and registration.
	if !client.current(w.settings()) {
		closeForAccessChange(conn)
		return
	}

	// Ends with the connection, which cancels the calls it started.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer w.stopWatching(conn)
	for {
		_, msg, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if !client.current(w.settings()) {
			closeForAccessChange(conn)
			return
		}
		var req request
		if json.Unmarshal(msg, &req) != nil || req.ID == nil {
			continue
		}
		// Apply subscription changes in wire order, including the final
		// unsubscribe on disconnect. Other calls may complete in any order.
		if req.Method == "StatsService.Watch" {
			w.answer(ctx, conn, user.name, req)
		} else {
			go w.answer(ctx, conn, user.name, req)
		}
	}
}

func (w *web) answer(ctx context.Context, conn *websocket.Conn, user string, req request) {
	resp := reply{JSONRPC: "2.0", ID: *req.ID}
	result, err := w.forward(ctx, conn, user, req)
	if err != nil {
		resp.Error = &pluginsdk.RPCError{Code: 1, Message: err.Error()}
		if e, ok := errors.AsType[*pluginsdk.RPCError](err); ok {
			resp.Error = e
		}
	} else {
		resp.Result = result
	}
	send(ctx, conn, resp)
}

// The core counts one watcher per connection. All browsers share the web
// plugin's connection, so forward their combined subscription state.
func (w *web) forward(ctx context.Context, conn *websocket.Conn, user string, req request) (json.RawMessage, error) {
	if err := w.permit(req.Method); err != nil {
		return nil, err
	}
	var on bool
	if req.Method != "StatsService.Watch" || len(req.Params) != 1 || json.Unmarshal(req.Params[0], &on) != nil {
		return w.core.Forward(ctx, user, req.Method, req.Params)
	}
	w.statsMu.Lock()
	defer w.statsMu.Unlock()
	wasWatching := w.watching[conn]
	delete(w.watching, conn)
	combined, _ := json.Marshal(on || len(w.watching) > 0)
	result, err := w.core.Forward(ctx, user, req.Method, []json.RawMessage{combined})
	if err == nil && on || err != nil && wasWatching {
		w.watching[conn] = true
	}
	return result, err
}

func (w *web) stopWatching(conn *websocket.Conn) {
	w.statsMu.Lock()
	defer w.statsMu.Unlock()
	if !w.watching[conn] {
		return
	}
	delete(w.watching, conn)
	if len(w.watching) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		defer cancel()
		// The browser's role may have just been revoked. The subscription
		// belongs to our plugin connection, which can always release it.
		if err := w.core.Call(ctx, "stats.watch", nil, false); err != nil {
			slog.Warn("Could not stop watching stats", "err", err)
		}
	}
}

// Events have no readOnly metadata. Only reviewed payloads may reach
// non-admins. In particular, sign-in events can contain one-time codes.
func publicEvent(name string) bool {
	switch name {
	case "job:update", "job:output", "config:changed", "annotations.changed", "stats.sample", "plugin.state",
		"mcp:audit", "mcp:notify", "mcp:review", "deploy.phase", "mcp.audit", "mcp.actions", "mcp.changed", "activity.item":
		return true
	}
	return false
}

// frontend/src/web/rpc.ts reloads the page only for this close code.
const accessChanged websocket.StatusCode = 4003

type session struct {
	user   identity
	access browserAccess
}

func (s session) current(cfg settings) bool {
	return s.access.role != "" && s.access == cfg.access(s.user)
}

func closeForAccessChange(conn *websocket.Conn) {
	_ = conn.Close(accessChanged, "Access changed")
}

func (w *web) connections() map[*websocket.Conn]session {
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.conns)
}

// An idle tab must also pick up a changed role or dashboard policy.
func (w *web) refreshAccess() {
	cfg := w.settings()
	for conn, client := range w.connections() {
		if !client.current(cfg) {
			go closeForAccessChange(conn)
		}
	}
}

// broadcast checks the current role even for an already open stream.
func (w *web) broadcast(name string, data json.RawMessage) {
	msg := map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"name": name, "data": data}}
	conns := w.connections()
	cfg := w.settings()
	var writes sync.WaitGroup
	for c, client := range conns {
		writes.Go(func() {
			switch {
			case !client.current(cfg):
				// A closing handshake must not delay events to other browsers.
				go closeForAccessChange(c)
			case cfg.DashboardOnly:
				// Even an admin gets only what the dashboard draws.
				if webaccess.DashboardEvent(name) {
					send(context.Background(), c, msg)
				}
			case client.access.role == "admin" || publicEvent(name):
				send(context.Background(), c, msg)
			}
		})
	}
	// Keep events in order without making each client wait for all the others.
	writes.Wait()
}

// send writes msg to a browser, and drops the connection when it cannot.
func send(ctx context.Context, conn *websocket.Conn, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		slog.Error("A message to the browser could not be encoded", "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		_ = conn.CloseNow()
	}
}
