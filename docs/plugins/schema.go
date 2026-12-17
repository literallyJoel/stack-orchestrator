// Package plugins embeds the plugin specs' machine-readable parts, so the Go
// code reads the same file the docs describe.
package plugins

import _ "embed"

// ManifestSchema is manifest.schema.json (JSON Schema 2020-12).
//
//go:embed manifest.schema.json
var ManifestSchema []byte
