package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/literallyJoel/stack-orchestrator/plugins/internal/authhttp"
	"tailscale.com/client/tailscale/apitype"
)

type whoIs interface {
	WhoIs(ctx context.Context, remoteAddr string) (*apitype.WhoIsResponse, error)
}

func tailnetUser(lc whoIs) func(*http.Request) string {
	return func(r *http.Request) string {
		who, err := lc.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil || who == nil || who.Node == nil || who.Node.IsTagged() || who.UserProfile == nil {
			return ""
		}
		return who.UserProfile.LoginName
	}
}

func serveTailnet(ctx context.Context, cfg settings, dataDir, serviceDir string, report func(string)) {
	ts, err := node(dataDir, cfg)
	if err != nil {
		report(err.Error())
		return
	}
	report("Waiting for Tailscale to connect. Check the network, auth key and device approval if this continues.")
	defer ts.Close()
	// ListenTLS calls Up with a background context. Make the initial join
	// cancellable when the user disables or restarts the plugin.
	if _, err := ts.Up(ctx); err != nil {
		if ctx.Err() == nil {
			slog.Error("Could not join Tailscale", "err", err)
			report("Tailscale could not connect. Check the auth key and device approval, then restart Tailscale.")
		}
		return
	}
	lc, err := ts.LocalClient()
	if err != nil {
		slog.Error("Could not identify tailnet users", "err", err)
		report("Restart Tailscale to retry identifying tailnet users.")
		return
	}
	handler, err := authhttp.Proxy(ctx, serviceDir, tailnetUser(lc))
	if err != nil {
		slog.Error("Could not reach the HTTPS service", "err", err)
		report("The HTTPS service’s private socket is unavailable. Check the service plugin’s data folder and restart that plugin.")
		return
	}
	// ListenTLS is tailnet-only. Funnel would expose the app publicly.
	l, err := ts.ListenTLS("tcp", ":443")
	if err != nil {
		slog.Error("Could not serve the app on the tailnet", "err", err)
		report("Check that MagicDNS and HTTPS are enabled in Tailscale, then restart Tailscale.")
		return
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	context.AfterFunc(ctx, func() { _ = srv.Close() })
	report("")
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		slog.Error("The tailnet listener stopped", "err", err)
		report("The tailnet listener stopped. Restart Tailscale to reconnect.")
	}
}
