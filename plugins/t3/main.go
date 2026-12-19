// Command t3 is the T3 Code plugin: the sign-in to T3 Code, the projects and
// models a handoff can use, and handoffs run as T3 threads. Build it with
// `go build -o bin/t3 .`.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/handoffprovider"
	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.T3.New()
	svc := &Service{p: p}
	p.Register(svc)
	p.Handle("t3.link_thread", svc.linkThread)
	p.Handle(handoffprovider.StatusMethod, svc.handoffStatus)
	p.Handle(handoffprovider.OptionsMethod, svc.Options)
	p.Handle(handoffprovider.StartMethod, svc.handoffStart)
	p.Handle(handoffprovider.RunMethod, svc.handoffRun)
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
