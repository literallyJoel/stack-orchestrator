// Command desktop connects saved servers through the local Tailscale client.
package main

import (
	"context"
	"os"

	"github.com/literallyJoel/stack-orchestrator/pkg/sysenv"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/tailscale"
)

func main() {
	// Connect returns this executable so that verification happens on the
	// same SSH connection as the dial, even with per-login approval.
	if len(os.Args) == 4 && (os.Args[1] == interactiveDial || os.Args[1] == batchDial) {
		os.Exit(ssh(context.Background(), os.Args[2], os.Args[3], os.Args[1], os.Stdin, os.Stdout, os.Stderr))
	}
	sysenv.Warm()
	p := plugin.Manifest.New()
	p.Handle("tailscale.Devices", devices)
	p.Handle("core.transport.Connect", connect)
	p.Handle("core.transport.Run", run)
	p.Handle("core.transport.TerminalCommand", terminalCommand)
	p.Handle("core.transport.IsLocal", isLocal)
	// External editors cannot be instructed to use Tailscale's SSH wrapper.
	p.Handle("core.transport.EditorAddress", func(target, string) *string { return nil })
	p.Main()
}
