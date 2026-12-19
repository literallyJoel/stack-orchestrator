// Command hello is the example plugin's server part and the template for new
// ones: one method, one MCP tool, one setting, one event and a badge on each
// overlay (ui/). Its desktop part is in desktop/. Build it with
// `go build -o bin/hello ./server`.
package main

import (
	"log/slog"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	plugin "github.com/literallyJoel/stack-orchestrator/plugins/hello"
)

// Hello serves the plugin's methods.
type Hello struct{ p *pluginsdk.Plugin }

// Greet greets name with the greeting setting, and tells the apps it did.
func (h *Hello) Greet(name string) (string, error) {
	var settings struct{ Greeting string }
	if err := h.p.Settings(&settings); err != nil {
		return "", err
	}
	slog.Info("Greeting", "name", name)
	if err := h.p.Emit("greeted", map[string]string{"name": name}); err != nil {
		return "", err
	}
	return settings.Greeting + ", " + name + "!", nil
}

func main() {
	p := plugin.Manifest.New()
	h := &Hello{p}
	p.Register(h)
	// An MCP tool is called with its input object as the one argument.
	p.Handle("hello.greet", func(input struct{ Name string }) (string, error) { return h.Greet(input.Name) })
	p.Main()
}
