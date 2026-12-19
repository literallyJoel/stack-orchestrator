package pluginsdk

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
)

// EmbeddedManifest holds plugin.json. Both commands share the
// same identity even when a release changes only the manifest.
type EmbeddedManifest string

type identity struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func (m EmbeddedManifest) identity() identity {
	var id identity
	if err := json.Unmarshal([]byte(m), &id); err != nil {
		panic(err)
	}
	if id.ID == "" || id.Version == "" {
		panic("missing plugin identity in embedded manifest")
	}
	return id
}

// New uses the identity compiled into the executable so the host can
// reject an archive whose manifest and binary disagree.
func (m EmbeddedManifest) New() *Plugin {
	id := m.identity()
	return New(id.ID, id.Version)
}

// Version is the plugin release, independent of its protocol versions.
func (m EmbeddedManifest) Version() string { return m.identity().Version }

// Main runs a plugin command. Cleanup runs after the connection context
// ends, including on startup failure, before the process can exit.
func (p *Plugin) Main(cleanup ...func()) {
	err := p.Run(context.Background())
	for _, stop := range cleanup {
		stop()
	}
	if err != nil {
		slog.Error("The plugin stopped", "err", err)
		os.Exit(1)
	}
}

// ReportWarning reports degraded service without turning a failed status
// notification into a startup failure. An empty message clears the warning.
func (p *Plugin) ReportWarning(message string) {
	if err := p.SetWarning(message); err != nil {
		slog.Warn("Could not report plugin status", "err", err)
	}
}
