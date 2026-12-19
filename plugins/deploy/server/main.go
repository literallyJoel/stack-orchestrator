// Command deploy is the deploy plugin: it rolls a stack out to a git ref and
// back to the images it ran before, and contributes the Blue-green swap
// strategy that replaces a service's containers without dropping requests.
// Build it with `go build -o bin/deploy ./server`.
package main

import (
	"context"
	"path/filepath"

	plugin "github.com/literallyJoel/stack-orchestrator/plugins/deploy"
)

func main() {
	p := plugin.Manifest.New()
	svc := &Service{p: p, history: &history{path: filepath.Join(p.DataDir(), "history.json")}, running: map[string]Rollout{}}
	p.OnConnect(func(context.Context) error { return svc.history.upgrade(p.AppDir()) })
	p.Register(svc)
	p.ProvideLogs(svc.logEntries)
	p.Handle("deploy.rollout", svc.rolloutTool)
	p.Handle("core.swapStrategy.Swap", svc.swap)
	p.Main()
}
