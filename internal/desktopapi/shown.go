package desktopapi

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// Events the app sends a desktop part, on its own stream only.
const (
	// NotificationActionEvent says the user chose one of the actions on one of
	// the plugin's notifications.
	NotificationActionEvent = "notifications.action"
	// MenuClickedEvent says the user clicked one of the plugin's menu items.
	MenuClickedEvent = "menu.clicked"
)

// Notification is a native notification, with buttons for its actions.
type Notification struct {
	// ID is the plugin's own; sending another with the same ID replaces it.
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Body    string   `json:"body"`
	Actions []Action `json:"actions"`
}

type Action struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ActionChosen is NotificationActionEvent's data.
type ActionChosen struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

// MenuItem is one of a plugin's items in the app's menu-bar menu. One without
// an ID is shown greyed out, as a status line.
type MenuItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// MenuClick is MenuClickedEvent's data.
type MenuClick struct {
	ID string `json:"id"`
}

// Menu is a plugin's menu items, under its name.
type Menu struct {
	Plugin string
	Name   string
	Items  []MenuItem
}

// shown keeps what each plugin shows through the app that can call it back:
// its stream, for the events its notifications and menu items send, and its
// menu items, which go when the stream ends.
type shown struct {
	mu    sync.Mutex
	peers map[string]*rpc.Peer
	menus map[string]Menu
}

// track records the calling plugin's stream and returns the plugin's ID.
func (s *shown) track(ctx context.Context) string {
	id, peer := plugin(ctx), rpc.PeerFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peers[id] != peer {
		s.peers[id] = peer
		go func() {
			<-peer.Done()
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.peers[id] == peer {
				delete(s.peers, id)
				delete(s.menus, id)
			}
		}()
	}
	return id
}

// send sends the plugin an event on the stream it last showed something on.
func (s *shown) send(plugin, name string, data any) {
	s.mu.Lock()
	peer := s.peers[plugin]
	s.mu.Unlock()
	if peer != nil {
		_ = peer.Send(name, data)
	}
}

func (a *API) notify(ctx context.Context, n Notification) error {
	if n.ID == "" || n.Title == "" {
		return errors.New("a notification needs an id and a title")
	}
	return a.app.Notify(a.shown.track(ctx), n)
}

// Act tells the plugin that the user chose action on its notification id.
// Only the plugin that sent the notification hears of it.
func (a *API) Act(plugin, id, action string) {
	a.shown.send(plugin, NotificationActionEvent, ActionChosen{ID: id, Action: action})
}

// setMenu replaces the plugin's menu items.
func (a *API) setMenu(ctx context.Context, items []MenuItem) error {
	id := plugin(ctx)
	m, err := a.settings.Manifest(id)
	if err != nil {
		return err
	}
	a.shown.track(ctx)
	a.shown.mu.Lock()
	defer a.shown.mu.Unlock()
	if len(items) == 0 {
		delete(a.shown.menus, id)
	} else {
		a.shown.menus[id] = Menu{Plugin: id, Name: m.Name, Items: items}
	}
	return nil
}

// Menus returns each plugin's menu items, by plugin ID.
func (a *API) Menus() []Menu {
	a.shown.mu.Lock()
	defer a.shown.mu.Unlock()
	return slices.SortedFunc(maps.Values(a.shown.menus), func(x, y Menu) int { return strings.Compare(x.Plugin, y.Plugin) })
}

// Click tells the plugin that the user clicked its menu item.
func (a *API) Click(plugin, item string) {
	a.shown.send(plugin, MenuClickedEvent, MenuClick{ID: item})
}
