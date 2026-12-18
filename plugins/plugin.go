// Package plugins provides the build-time identity of each plugin.
package plugins

import (
	_ "embed"
	"encoding/json"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// Server and desktop entry points share a manifest. Separate variables let
// the linker drop other plugins, including the example, from each binary.
type manifest string

var (
	//go:embed agents/plugin.json
	Agents manifest

	//go:embed deploy/plugin.json
	Deploy manifest

	//go:embed deploy-migrations/plugin.json
	DeployMigrations manifest

	//go:embed git/plugin.json
	Git manifest

	//go:embed handoff/plugin.json
	Handoff manifest

	//go:embed hello/plugin.json
	Hello manifest

	//go:embed logs/plugin.json
	Logs manifest

	//go:embed mcp/plugin.json
	MCP manifest

	//go:embed ssh/plugin.json
	SSH manifest

	//go:embed t3/plugin.json
	T3 manifest

	//go:embed tailscale/plugin.json
	Tailscale manifest

	//go:embed web/plugin.json
	Web manifest
)

// New uses the identity compiled into the executable so the host can
// reject an archive whose manifest and binary disagree.
func (m manifest) New() *pluginsdk.Plugin {
	var identity struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(m), &identity); err != nil {
		panic(err)
	}
	if identity.ID == "" || identity.Version == "" {
		panic("missing plugin identity in embedded manifest")
	}
	return pluginsdk.New(identity.ID, identity.Version)
}
