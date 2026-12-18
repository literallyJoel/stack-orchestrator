package desktop

import (
	"log"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

func clientSettingsPath(appDir string) string { return filepath.Join(appDir, "client.json") }

type clientSettings struct {
	// Server is the server the app connects to.
	Server Target `json:"server"`
	// Servers are the saved servers on other computers.
	Servers []Target `json:"servers"`
	// Editor is the editor ID that Open in editor uses; "" picks one.
	Editor string `json:"editor,omitempty"`
}

func loadClientSettings(appDir string) clientSettings {
	s, err := readClientSettings(appDir)
	if err != nil {
		log.Printf("Read client settings: %v", err)
		return clientSettings{Server: thisComputer, Servers: []Target{}}
	}
	return s
}

// readClientSettings reads client.json.
func readClientSettings(appDir string) (clientSettings, error) {
	var s clientSettings
	if err := store.ReadJSON(clientSettingsPath(appDir), &s); err != nil {
		return s, err
	}
	if s.Servers == nil {
		s.Servers = []Target{}
	}
	if s.Server.Transport == "" {
		s.Server = thisComputer
	}
	return s, nil
}

func (s clientSettings) save(dir string) error {
	return store.WriteJSONFile(clientSettingsPath(dir), s, 0o600)
}

func (c *Conn) updateSettings(edit func(*clientSettings) error) error {
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	s, err := readClientSettings(c.appDir)
	if err != nil {
		return err
	}
	if err := edit(&s); err != nil {
		return err
	}
	return s.save(c.appDir)
}
