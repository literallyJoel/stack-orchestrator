// Command agents is the agent tools plugin: it installs the command-line
// agents and signs in to them, each in its own managed home. Build it with
// `go build -o bin/agents .`.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.Agents.New()
	svc := newService(p)
	p.Register(svc)
	p.OnBroadcast(overlayCreated, func(data json.RawMessage) { recordCreator(p, data) })
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
