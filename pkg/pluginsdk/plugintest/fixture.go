// Package plugintest sets up isolated host state for plugin unit tests.
package plugintest

import (
	"os"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// Isolate gives p temporary plugin data and returns a workspace switcher.
// It changes the process environment, so use it in serial tests.
func Isolate(t testing.TB, p *pluginsdk.Plugin) func(root string) {
	t.Helper()
	t.Setenv(protocol.DataDirEnv, protocol.DataDir(t.TempDir(), p.ID()))
	if err := os.MkdirAll(p.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	return func(root string) {
		t.Helper()
		if err := config.WriteWorkspace(p.AppDir(), root); err != nil {
			t.Fatal(err)
		}
	}
}
