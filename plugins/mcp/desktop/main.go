// Command desktop is the agent connection plugin's desktop part: the MCP
// server on this computer that agents here connect to, which relays their
// requests to the server the app is connected to. Build it with
// `go build -o bin/mcp-desktop ./desktop`.
package main

import (
	"context"

	plugin "github.com/literallyJoel/stack-orchestrator/plugins/mcp"
)

func main() {
	p := plugin.Manifest.New()
	svc := &Service{
		app:     p.Core,
		emit:    p.Emit,
		dataDir: p.DataDir(),
	}
	p.Register(svc)
	p.OnConnect(func(ctx context.Context) error {
		svc.resume(ctx)
		return nil
	})
	p.Main(svc.stop)
}
