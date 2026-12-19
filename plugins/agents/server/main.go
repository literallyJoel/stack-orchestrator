// Command agents is the agent tools plugin: it installs the command-line
// agents and signs in to them, each in its own managed home. Build it with
// `go build -o bin/agents ./server`.
package main

import (
	"encoding/json"

	plugin "github.com/literallyJoel/stack-orchestrator/plugins/agents"
)

func main() {
	p := plugin.Manifest.New()
	svc := newService(p)
	p.Register(svc)
	p.OnBroadcast(overlayCreated, func(data json.RawMessage) { recordCreator(p, data) })
	p.Main(svc.login.Close)
}
