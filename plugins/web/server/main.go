// Command web serves the app to browsers (docs/plugins): the same React app,
// built with `npm run build:web`, whose calls and events it forwards to the
// core over a WebSocket as the signed-in web user. It listens on 127.0.0.1;
// a reverse proxy or an authenticated plugin can bring other machines to it.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/authhttp"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/web"
)

// app is the app shell: prepare.sh copies frontend/dist-web here for the build.
//
//go:embed all:app
var appFiles embed.FS

func main() {
	p := plugin.Manifest.New()
	static, err := fs.Sub(appFiles, "app")
	if err != nil {
		panic(err)
	}
	w := newWeb(p.Core, static, func() settings {
		var s settings
		if err := p.Settings(&s); err != nil {
			slog.Error("The settings could not be read", "err", err)
		}
		return s
	})
	p.WatchEvents(w.broadcast)
	p.OnEvent(pluginsdk.SettingsChangedEvent, func(json.RawMessage) { w.refreshAccess() })
	p.OnConnect(func(ctx context.Context) error { return w.listen(ctx, p.DataDir(), p.ReportWarning) })
	p.Main(w.servers.Wait)
}

// Only the private socket accepts identities verified by another plugin.
func (w *web) listen(ctx context.Context, dataDir string, setWarning func(string)) error {
	cfg := w.settings()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port))
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("the web server could not listen: %w", err)
	}
	w.serve(ctx, l, w.handler(w.localUser))
	slog.Info("Serving the app", "address", addr)
	relay, err := authhttp.Listen(dataDir)
	if err != nil {
		slog.Error("Could not open the private Web socket", "err", err)
		setWarning("Local access is available. Check permissions on the Web access data folder and restart Web access to accept connections from other plugins.")
		return nil
	}
	w.serve(ctx, relay, w.handler(relayUser))
	return nil
}

func (w *web) serve(ctx context.Context, l net.Listener, handler http.Handler) {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// Server.Close leaves upgraded WebSockets open. Their reads must
		// also end when the plugin loses its connection to the host.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	w.servers.Go(func() {
		<-ctx.Done()
		_ = srv.Close()
	})
	w.servers.Go(func() {
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("The web server stopped", "err", err)
		}
	})
}
