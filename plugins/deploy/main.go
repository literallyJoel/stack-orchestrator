// Command deploy is the deploy plugin: it rolls a stack out to a git ref and
// back to the images it ran before, and contributes the Blue-green swap
// strategy that replaces a service's containers without dropping requests.
// Build it with `go build -o bin/deploy .`.
package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.Deploy.New()
	svc := &Service{p: p, history: &history{path: filepath.Join(p.DataDir(), "history.json")}, running: map[string]Rollout{}}
	p.OnConnect(func(context.Context) error { return svc.history.upgrade(p.AppDir()) })
	p.Register(svc)
	p.ProvideLogs(svc.logEntries)
	p.Handle("deploy.rollout", svc.rolloutTool)
	p.Handle("core.swapStrategy.Swap", svc.swap)
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
