// Command handoff is the handoffs plugin: it hands repo work to a command-line
// agent, through the agents plugin, or to a plugin that contributes its
// handoff.provider point, falling back to backups when a run fails. Build it
// with `go build -o bin/handoff ./server`.
package main

import plugin "github.com/literallyJoel/stack-orchestrator/plugins/handoff"

func main() {
	p := plugin.Manifest.New()
	p.Register(&Service{p: p})
	p.Main()
}
