// Command mcp is the agent connection plugin: it serves the MCP server agents
// connect to, with the core's tools and those of the plugins that declare
// some, and writes the server into the agents' configs. Build it with
// `go build -o bin/mcp ./server`.
package main

import (
	"context"

	plugin "github.com/literallyJoel/stack-orchestrator/plugins/mcp"
)

func main() {
	p := plugin.Manifest.New()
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
	p.Main(svc.stop)
}
