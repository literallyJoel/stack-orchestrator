// Command logs supplies a searchable log viewer for Compose stacks.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/literallyJoel/stack-orchestrator/plugins"
)

type settings struct {
	Managed                bool
	Endpoint, Token        string
	RetentionDays, DiskGiB int
	Projects, Exclude      []string
}

func main() {
	p := plugins.Logs.New()
	svc := &service{core: p.Core}
	p.Register(svc)
	var wg sync.WaitGroup
	p.OnConnect(func(ctx context.Context) error {
		var cfg settings
		if err := p.Settings(&cfg); err != nil {
			return err
		}
		for _, name := range cfg.Exclude {
			if !logging.ValidService(name) {
				return errors.New("Check the excluded service names in Logs settings.")
			}
		}
		svc.exclude = cfg.Exclude
		if cfg.Managed {
			svc.projects = cfg.Projects
		}
		// Image pulls can outlast the plugin handshake.
		wg.Go(func() {
			if err := svc.connect(ctx, cfg, func(message string) { _ = p.SetWarning(message) }, p.DataDir()); err != nil {
				_ = p.SetWarning(err.Error())
			}
		})
		return nil
	})
	err := p.Run(context.Background())
	wg.Wait()
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("The Logs plugin stopped", "err", err)
		os.Exit(1)
	}
}

func (s *service) connect(ctx context.Context, cfg settings, warn func(string), dir string) error {
	managed := project{dir, cfg}
	if cfg.Managed {
		warn("Starting the log containers…")
		url, err := managed.start(ctx)
		if err != nil {
			return err
		}
		defer func() {
			if managed.stop() != nil {
				slog.Warn("Could not stop the managed log containers")
			}
		}()
		cfg.Endpoint, cfg.Token = url, ""
	}
	store, err := newVictoria(cfg.Endpoint, cfg.Token)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.store = store
	s.mu.Unlock()
	warn("")
	if cfg.Managed {
		managed.watch(ctx, warn)
	}
	return nil
}
