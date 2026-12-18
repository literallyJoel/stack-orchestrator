// Command handoff is the handoffs plugin: it hands repo work to a command-line
// agent, through the agents plugin, or to a plugin that contributes its
// handoff.provider point, falling back to backups when a run fails. Build it
// with `go build -o bin/handoff .`.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.Handoff.New()
	p.Register(&Service{p: p})
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
