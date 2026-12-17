// Command mcp is the agent connection plugin: it serves the MCP server agents
// connect to, with the core's tools and those of the plugins that declare
// some, and writes the server into the agents' configs. Build it with
// `go build -o bin/mcp .`.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.MCP.New()
	svc := newService(p)
	p.Register(svc)
	svc.watchCore()
	p.OnConnect(func(ctx context.Context) error {
		if err := svc.refreshTools(ctx); err != nil {
			return err
		}
		svc.resume()
		return nil
	})
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
