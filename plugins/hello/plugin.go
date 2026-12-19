// Package hello embeds the identity shared by the plugin's entry points.
package hello

import (
	_ "embed"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

//go:embed plugin.json
var Manifest pluginsdk.EmbeddedManifest
