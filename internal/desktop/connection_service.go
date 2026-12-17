package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/editor"
)

// ConnectionService chooses the server the app works with: the one on this
// computer, or a saved server on another, reached through its transport.
type ConnectionService struct {
	c *Conn
	// progress receives each step of UpdateServer, which updating allows one
	// at a time.
	progress func(ServerUpdateProgress)
	updating sync.Mutex
}

func (s *ConnectionService) State() ConnectionState { return s.c.State() }

// UseLocal switches to the server on this computer, starting it if needed.
func (s *ConnectionService) UseLocal() error { return s.c.Use(thisComputer) }

// Servers returns the saved servers on other computers.
func (s *ConnectionService) Servers() ([]Target, error) {
	settings, err := readClientSettings(s.c.appDir)
	return settings.Servers, err
}

// SaveServer adds a server, or changes a saved one, and returns it as saved.
// Its transport must be running, and checks the settings first.
func (s *ConnectionService) SaveServer(t Target) (Target, error) {
	t.Label = strings.TrimSpace(t.Label)
	if t.Transport == "" || t.isThisComputer() {
		return Target{}, errors.New("choose how the app reaches the server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	tr, err := s.c.transport(ctx, t.Transport)
	if err != nil {
		return Target{}, err
	}
	if _, err := tr.IsLocal(ctx, t.Settings); err != nil {
		return Target{}, err
	}
	err = s.c.updateSettings(func(settings *clientSettings) error {
		if t.ID == "" {
			t.ID = rand.Text()
			settings.Servers = append(settings.Servers, t)
			return nil
		}
		idx := serverIndex(settings.Servers, t.ID)
		if idx < 0 {
			return errors.New("this server is no longer saved")
		}
		settings.Servers[idx] = t
		return nil
	})
	return t, err
}

// UseServer switches to a saved server. The app only switches once that
// server answers.
func (s *ConnectionService) UseServer(id string) error {
	return s.c.selectServer(func(settings clientSettings) (Target, error) {
		idx := serverIndex(settings.Servers, id)
		if idx < 0 {
			return Target{}, errors.New("this server is no longer saved")
		}
		return settings.Servers[idx], nil
	})
}

func (s *ConnectionService) DeleteServer(id string) error {
	return s.c.updateSettings(func(settings *clientSettings) error {
		if settings.Server.ID == id {
			return errors.New("switch to another server before removing this one")
		}
		if idx := serverIndex(settings.Servers, id); idx >= 0 {
			settings.Servers = slices.Delete(settings.Servers, idx, idx+1)
		}
		return nil
	})
}

func serverIndex(servers []Target, id string) int {
	return slices.IndexFunc(servers, func(t Target) bool { return t.ID == id })
}

// Retry reconnects and lets the transport ask for authentication if needed.
func (s *ConnectionService) Retry() error {
	return s.c.selectServer(func(settings clientSettings) (Target, error) { return settings.Server, nil })
}

// CancelConnect stops connecting to the server the user chose.
func (s *ConnectionService) CancelConnect() { s.c.cancelConnecting() }

// EditorChoice is the editor that Open in editor uses, and the editors to
// choose from.
type EditorChoice struct {
	Selected editor.Editor   `json:"selected"`
	Editors  []editor.Editor `json:"editors"`
	// Available is whether the connected server's folders can open in the
	// selected editor: always on this computer, and elsewhere when the
	// server's transport gives the editor an address.
	Available bool `json:"available"`
}

// Editor returns the editor that Open in editor uses on this computer.
func (s *ConnectionService) Editor() EditorChoice {
	choice := EditorChoice{Selected: editor.Choose(loadClientSettings(s.c.appDir).Editor), Editors: editor.List()}
	s.c.mu.Lock()
	session := s.c.client
	s.c.mu.Unlock()
	if session != nil {
		ctx, cancel := context.WithTimeout(context.Background(), callWait)
		defer cancel()
		_, err := session.editorAddress(ctx, choice.Selected.ID)
		choice.Available = err == nil
	}
	return choice
}

// SetEditor saves the editor that Open in editor uses on this computer.
func (s *ConnectionService) SetEditor(id string) error {
	if !editor.Valid(id) {
		return fmt.Errorf("unknown editor %q", id)
	}
	return s.c.updateSettings(func(settings *clientSettings) error {
		settings.Editor = id
		return nil
	})
}
