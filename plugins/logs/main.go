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
			svc.connect(ctx, cfg, func(message string) { _ = p.SetWarning(message) }, p.DataDir())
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

func (s *service) connect(ctx context.Context, cfg settings, warn func(string), dir string) {
	fail := func(err error) {
		s.mu.Lock()
		s.startErr = err
		s.mu.Unlock()
		warn(err.Error())
	}
	managed := project{dir, cfg}
	if cfg.Managed {
		warn("Starting the log containers…")
		url, err := managed.start(ctx)
		if err != nil {
			fail(err)
			return
		}
		defer func() {
			if err := managed.stop(); err != nil {
				slog.Warn("Could not stop the managed log containers", "err", err)
			}
		}()
		cfg.Endpoint, cfg.Token = url, ""
	}
	store, err := newVictoria(cfg.Endpoint, cfg.Token)
	if err != nil {
		fail(err)
		return
	}
	s.mu.Lock()
	s.store = store
	s.startErr = nil
	s.mu.Unlock()
	warn("")
	if cfg.Managed {
		managed.watch(ctx, warn)
	}
}
