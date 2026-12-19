// Command t3 is the T3 Code plugin: the sign-in to T3 Code, the projects and
// models a handoff can use, and handoffs run as T3 threads. Build it with
// `go build -o bin/t3 ./server`.
package main

import (
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/handoffprovider"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/t3"
)

func main() {
	p := plugin.Manifest.New()
	svc := &Service{p: p}
	p.Register(svc)
	p.Handle("t3.link_thread", svc.linkThread)
	p.Handle(handoffprovider.StatusMethod, svc.handoffStatus)
	p.Handle(handoffprovider.OptionsMethod, svc.Options)
	p.Handle(handoffprovider.StartMethod, svc.handoffStart)
	p.Handle(handoffprovider.RunMethod, svc.handoffRun)
	p.Main()
}
