// Package desktopapi is the desktop API (docs/plugins/desktop-api.md): the
// methods a plugin's desktop part calls on the app it runs in, and the events
// the app sends it. What a desktop part asks the user or keeps in the
// keychain stays on this computer, and goes only to that plugin's stream.
package desktopapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// App is what the desktop app does for the API.
type App interface {
	// OpenURL opens the URL with the system's handler for its scheme.
	OpenURL(url string) error
	// OpenTerminal opens a terminal window that runs argv.
	OpenTerminal(argv []string) error
	// Notify shows the plugin's notification.
	Notify(plugin string, n Notification) error
	// CallServer calls a method on the server the app is connected to.
	CallServer(ctx context.Context, method string, args []any) (json.RawMessage, error)
	// ServerBuild says which server this app was made for.
	ServerBuild() ServerBuild
}

// ServerBuild is the server this app was made for, which a plugin can install
// on a host.
type ServerBuild struct {
	// Release is the version of the release to download, such as 1.4.0, or ""
	// for a development build.
	Release string `json:"release"`
	// Contract is the fingerprint of the server's API that the app uses.
	Contract string `json:"contract"`
	// Source is the checkout a development build builds the server from, or ""
	// when it has none.
	Source string `json:"source"`
}

// API serves the desktop API to the desktop parts.
type API struct {
	settings *settings.Store
	prompts  *Prompts
	app      App
	shown    shown
}

// New returns the desktop API over the desktop parts' settings, asking the
// user through prompts and doing the rest through app.
func New(settings *settings.Store, prompts *Prompts, app App) *API {
	return &API{settings: settings, prompts: prompts, app: app, shown: shown{peers: map[string]*rpc.Peer{}, menus: map[string]Menu{}}}
}

// Register serves the desktop API's methods on srv, which serves the desktop
// parts' streams with each one's caller in its context.
func (a *API) Register(srv *rpc.Server) {
	srv.Handle("prompt.ask", a.ask)
	srv.Handle("keychain.get", a.getSecret)
	srv.Handle("keychain.set", a.setSecret)
	srv.Handle("keychain.delete", a.deleteSecret)
	srv.Handle("open.url", a.openURL)
	srv.Handle("open.deepLink", a.openDeepLink)
	srv.Handle("open.terminal", a.openTerminal)
	srv.Handle("notifications.send", a.notify)
	srv.Handle("menu.set", a.setMenu)
	srv.Handle("server.call", a.callServer)
	srv.Handle("server.build", a.serverBuild)
	srv.Handle("settings.get", a.getSettings)
	srv.Handle("settings.set", a.setSettings)
}

func plugin(ctx context.Context) string { return identity.CallerFrom(ctx).PluginID() }

// ask shows the plugin's prompt and returns the answer, or nil when the user
// cancels it.
func (a *API) ask(ctx context.Context, prompt Prompt) (*string, error) {
	if !slices.Contains(kinds, prompt.Kind) {
		return nil, fmt.Errorf("a prompt's kind is text, secret, confirm or hostKey, not %q", prompt.Kind)
	}
	m, err := a.settings.Manifest(plugin(ctx))
	if err != nil {
		return nil, err
	}
	answer, err := a.prompts.Ask(ctx, m.Name, prompt)
	if err != nil || answer == nil {
		return nil, err
	}
	// Revealed only here, for the asking plugin's own stream.
	text := answer.Reveal()
	return &text, nil
}

// The keychain is the plugin's on this computer, apart from its secrets on any
// server (settings.Desktop.Keychain).
func (a *API) getSecret(ctx context.Context, name string) (*string, error) {
	return a.settings.Secret(plugin(ctx), name)
}

func (a *API) setSecret(ctx context.Context, name, value string) error {
	return a.settings.SetSecret(plugin(ctx), name, value)
}

func (a *API) deleteSecret(ctx context.Context, name string) error {
	return a.settings.DeleteSecret(plugin(ctx), name)
}

func (a *API) openURL(page string) error {
	if err := protocol.CheckPage(page); err != nil {
		return err
	}
	return a.app.OpenURL(page)
}

// openDeepLink opens a link to another app, such as vscode://. Pages go
// through open.url, and file URLs could run a program.
func (a *API) openDeepLink(link string) error {
	u, err := url.Parse(link)
	if err != nil || u.Scheme == "" || slices.Contains([]string{"http", "https", "file"}, u.Scheme) {
		return fmt.Errorf("a deep link opens another app, such as vscode://…, not %q", link)
	}
	return a.app.OpenURL(link)
}

func (a *API) openTerminal(argv []string) error {
	if len(argv) == 0 {
		return errors.New("the terminal needs a command to run")
	}
	return a.app.OpenTerminal(argv)
}

// callServer is how a desktop part reaches its own server part. Methods are
// named for their plugin, so the prefix keeps it from the core and from other
// plugins, which the manifest reserves the core's namespaces against.
func (a *API) callServer(ctx context.Context, method string, args []any) (any, error) {
	if !strings.HasPrefix(method, plugin(ctx)+".") {
		return nil, fmt.Errorf("a desktop part calls only its own plugin's methods on the server, not %q", method)
	}
	return a.app.CallServer(ctx, method, args)
}

func (a *API) serverBuild() ServerBuild { return a.app.ServerBuild() }

func (a *API) getSettings(ctx context.Context) (map[string]any, error) {
	values, err := a.settings.Get(plugin(ctx))
	if err != nil {
		return nil, err
	}
	return settings.Reveal(values), nil
}

func (a *API) setSettings(ctx context.Context, values map[string]any) error {
	return a.settings.Set(plugin(ctx), values)
}
