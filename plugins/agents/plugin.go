// Package agents embeds the identity shared by the plugin's entry points.
package agents

import (
	_ "embed"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

//go:embed plugin.json
var Manifest pluginsdk.EmbeddedManifest
