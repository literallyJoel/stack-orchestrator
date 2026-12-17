// Command tailscale publishes a plugin's authenticated HTTP service on a tailnet.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/plugins"
)

type settings struct {
	Hostname string
	AuthKey  string
}

func main() {
	p := plugins.Tailscale.New()
	// The host broadcasts our own transition to running after it registers
	// our extension point. The first lookup must wait for that registration.
	changes := make(chan struct{}, 1)
	p.OnBroadcast("plugin.state", func(json.RawMessage) {
		select {
		case changes <- struct{}{}:
		default:
		}
	})
	var wg sync.WaitGroup
	p.OnConnect(func(ctx context.Context) error {
		var cfg settings
		if err := p.Settings(&cfg); err != nil {
			return err
		}
		report := func(message string) {
			if err := p.SetWarning(message); err != nil {
				slog.Warn("Could not report tailnet status", "err", err)
			}
		}
		wg.Go(func() {
			watchServices(ctx, changes, func() ([]string, error) {
				return p.Core.Contributors(ctx, "tailscale.https")
			}, func(ctx context.Context, id string) {
				serveTailnet(ctx, cfg, p.DataDir(), protocol.DataDir(p.AppDir(), id), report)
			}, report)
		})
		return nil
	})
	err := p.Run(context.Background())
	wg.Wait()
	if err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}

// Only one service may own the HTTPS origin. Stop its node before reusing
// the state directory. Status warnings also trigger plugin.state events.
func watchServices(ctx context.Context, changes <-chan struct{}, contributors func() ([]string, error), serve func(context.Context, string), report func(string)) {
	var active, warning string
	var cancel context.CancelFunc
	var worker sync.WaitGroup
	stop := func() {
		if cancel != nil {
			cancel()
			worker.Wait()
			cancel = nil
		}
	}
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
		}
		ids, err := contributors()
		var id, message string
		switch {
		case err != nil:
			message = "Could not find HTTPS services. Restart Tailscale to retry."
		case len(ids) == 0:
			message = "Enable a plugin that offers an HTTPS service on this server."
		case len(ids) == 1:
			id = ids[0]
		default:
			message = "More than one plugin offers HTTPS. Enable only one service at a time."
		}
		if id == active && message == warning {
			continue
		}
		stop()
		active, warning = id, message
		if message != "" {
			report(message)
			continue
		}
		child, end := context.WithCancel(ctx)
		cancel = end
		worker.Go(func() { serve(child, id) })
	}
}
