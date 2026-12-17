// Command desktop is the hello plugin's desktop part, the template for new
// ones: the desktop app runs it on the user's computer, before it connects to
// a server. It logs that it started and serves one method, which the plugin's
// UI calls on this computer, and the SDK answers the app's health checks and
// stops it when asked. Build it with `go build -o bin/hello-desktop ./desktop`.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/literallyJoel/stack-orchestrator/plugins"
)

func main() {
	p := plugins.Hello.New()
	p.OnConnect(func(context.Context) error {
		slog.Info("Hello from this computer")
		return nil
	})
	// The settings are this computer's, apart from the server part's.
	p.Handle("hello.GreetHere", func(name string) (string, error) {
		var settings struct{ Greeting string }
		if err := p.Settings(&settings); err != nil {
			return "", err
		}
		return settings.Greeting + " from this computer, " + name + "!", nil
	})
	if err := p.Run(context.Background()); err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}
