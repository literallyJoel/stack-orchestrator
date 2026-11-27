package desktop

import (
	"log"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

func clientSettingsPath(appDir string) string { return filepath.Join(appDir, "client.json") }

type clientSettings struct {
	Server Target `json:"server"`
}

func loadClientSettings(appDir string) clientSettings {
	s, err := readClientSettings(appDir)
	if err != nil {
		log.Printf("Read client settings: %v", err)
		return clientSettings{Server: Target{Kind: "local"}}
	}
	return s
}

func readClientSettings(appDir string) (clientSettings, error) {
	var s clientSettings
	if err := store.ReadJSON(clientSettingsPath(appDir), &s); err != nil {
		return s, err
	}
	if s.Server.validate() != nil {
		s.Server = Target{Kind: "local"}
	}
	return s, nil
}

func (s clientSettings) save(dir string) error {
	return store.WriteJSONFile(clientSettingsPath(dir), s, 0o600)
}
