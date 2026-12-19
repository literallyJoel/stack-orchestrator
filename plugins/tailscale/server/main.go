// Command tailscale publishes a plugin's authenticated HTTP service on a tailnet.
package main

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/authhttp"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/tailscale"
)

type settings struct {
	Hostname string
	AuthKey  string
}

func main() {
	p := plugin.Manifest.New()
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
		report := p.ReportWarning
		wg.Go(func() {
			watchServices(ctx, changes, func() ([]string, error) {
				return p.Core.Contributors(ctx, "tailscale.https")
			}, func(ctx context.Context, id string) {
				serveTailnet(ctx, cfg, p.DataDir(), authhttp.ServiceDir(p.AppDir(), id), report)
			}, report)
		})
		return nil
	})
	p.Main(wg.Wait)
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
