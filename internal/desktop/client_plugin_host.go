package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/shell"
)

// clientDir is the app's own folder for the plugins installed on this
// computer: their store (<client dir>/plugins), run folder and data folders.
// A server on this computer keeps its own plugins in appDir itself.
func clientDir(appDir string) string { return filepath.Join(appDir, "client") }

// clientPlugins runs the desktop parts of the plugins installed on this
// computer, with the supervisor the server runs server parts with, and serves
// them the desktop API.
type clientPlugins struct {
	store    *store.Store
	settings *settings.Store
	host     *host.Supervisor
	api      *desktopapi.API
	service  *server.PluginService
}

// newClientPlugins returns this computer's plugins, which send their states
// and events to emit, ask the user through prompts and have app do the rest
// of what they ask. Nothing starts until start.
func newClientPlugins(appDir string, emit func(name string, data any), prompts *desktopapi.Prompts, app desktopapi.App) *clientPlugins {
	dir := clientDir(appDir)
	st := store.Open(dir)
	ps := settings.Open(dir, st, settings.Desktop)
	// The app's own point, core.transport, is picked per saved server, and
	// desktop parts own no points, so nothing is picked here.
	noPicks := func(string) (string, error) { return "", nil }
	sup := host.New(dir, host.DesktopPart, st, ps, noPicks, emit)
	api := desktopapi.New(ps, prompts, app)
	api.Register(sup.API())
	require := func(ctx context.Context, ids []string) error {
		_, err := app.CallServer(ctx, "PluginService.EnsureDependencies", []any{ids})
		return err
	}
	return &clientPlugins{store: st, settings: ps, host: sup, api: api, service: server.NewPluginService(st, sup, ps, catalogue.URL, require)}
}

// start starts the desktop parts, then connect. A transport a desktop part
// supplies is then already starting when the connection asks for it. The
// parts run whether or not a window is shown, as in menu-bar-only mode.
func (c *clientPlugins) start(connect func()) {
	c.host.Start()
	connect()
}

// call calls a method of a plugin's desktop part for the UI SDK's call, and
// reports whether the method is one: the installed plugin's manifest lists it
// under desktop.methods. The rest are the server's.
func (c *clientPlugins) call(method string, args []any) (result any, ok bool, err error) {
	id, _, _ := strings.Cut(method, ".")
	m, err := c.settings.Manifest(id)
	if err != nil || m.Desktop == nil || !slices.ContainsFunc(m.Desktop.Methods, func(x manifest.Method) bool { return x.Name == method }) {
		return nil, false, nil
	}
	raw, err := marshalArgs(args)
	if err != nil {
		return nil, true, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	if err := c.host.WaitForStart(ctx, id); err != nil {
		return nil, true, err
	}
	out, err := c.host.Call(context.Background(), method, raw)
	return out, true, err
}

// transport returns the transport the plugin id contributes to the app's
// core.transport, while it runs here and fits the point's version. The saved
// server that names the plugin is the pick an exclusive point otherwise has.
func (c *clientPlugins) transport(ctx context.Context, id string) (transport, error) {
	if err := c.host.WaitForStart(ctx, id); err != nil {
		return nil, err
	}
	ids, err := c.host.Contributors(host.TransportPoint)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ids, id) {
		return nil, fmt.Errorf("the %s plugin isn't running on this computer", id)
	}
	m, err := c.settings.Manifest(id)
	if err != nil {
		return nil, err
	}
	t := pluginTransport{host: c.host, id: id}
	if m.Transport != nil {
		t.security = *m.Transport
	}
	return t, nil
}

func marshalArgs(args []any) ([]json.RawMessage, error) {
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		var err error
		if raw[i], err = json.Marshal(a); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

// desktopActions does what desktop parts ask of the app through the desktop
// API: it opens pages, apps and terminals, shows notifications, and calls the
// server.
type desktopActions struct {
	notifications *desktopNotifications
	// server is the app's connection, which desktop parts call their server
	// parts over.
	server endpoint
	// notify is whether this system shows desktop notifications.
	notify bool
}

func (desktopActions) OpenURL(url string) error { return application.Get().Browser.OpenURL(url) }

func (desktopActions) OpenTerminal(argv []string) error { return openTerminal(shell.Join(argv)) }

func (d desktopActions) CallServer(ctx context.Context, method string, args []any) (json.RawMessage, error) {
	var result json.RawMessage
	err := callServerContext(ctx, d.server, method, &result, args...)
	return result, err
}

func (desktopActions) ServerBuild() desktopapi.ServerBuild { return serverBuild() }

func (d desktopActions) Notify(plugin string, n desktopapi.Notification) error {
	if d.notify {
		go d.notifications.sendPlugin(plugin, n)
	}
	return nil
}

// ClientPluginService manages the plugins installed on this computer, whose
// desktop parts the app runs: the Plugins page's "This computer" group. Its
// methods are PluginService's, over the app's own store.
type ClientPluginService struct {
	p *clientPlugins
	c *Conn
}

func (s *ClientPluginService) List(ctx context.Context) ([]server.PluginInfo, error) {
	return s.p.service.List(ctx)
}

// Enable turns the plugin on and starts its desktop part. A connection that
// was waiting for it, such as to a server its transport reaches, tries again
// now instead of after its delay.
func (s *ClientPluginService) Enable(id string) error {
	if err := s.p.service.Enable(id); err != nil {
		return err
	}
	s.c.retryIfDisconnected()
	return nil
}

func (s *ClientPluginService) Disable(id string) error { return s.p.service.Disable(id) }

// Restart stops the plugin's desktop part and starts it again, which applies
// settings it reads only as it starts. A disabled plugin stays off.
func (s *ClientPluginService) Restart(id string) error { return s.p.service.Restart(id) }

// Dependents lists what stops working in each enabled plugin on this computer
// that depends on the plugin.
func (s *ClientPluginService) Dependents(id string) ([]host.Dependent, error) {
	return s.p.service.Dependents(id)
}

func (s *ClientPluginService) Logs(id string, lines int) []string { return s.p.service.Logs(id, lines) }

// Settings returns the plugin's settings on this computer, with each secret
// that is set as "[hidden]".
func (s *ClientPluginService) Settings(id string) (map[string]any, error) {
	return s.p.service.Settings(id)
}

// SetSettings replaces the plugin's settings on this computer, as
// PluginService.SetSettings does on the server.
func (s *ClientPluginService) SetSettings(id string, values map[string]any) error {
	return s.p.service.SetSettings(id, values)
}

// Available lists the catalogue's plugin versions that have a desktop part
// built for this computer.
func (s *ClientPluginService) Available(ctx context.Context) (catalogue.Catalogue, error) {
	c, err := s.p.service.Available(ctx)
	if err != nil {
		return c, err
	}
	for id, versions := range c.Plugins {
		c.Plugins[id] = slices.DeleteFunc(versions, func(v catalogue.Version) bool {
			_, built := v.Archives[catalogue.Platform]
			return !v.Desktop || !built
		})
		if len(c.Plugins[id]) == 0 {
			delete(c.Plugins, id)
		}
	}
	return c, nil
}

// Install downloads a plugin version built for this computer, checks it
// against the catalogue's SHA-256 and installs it, not yet enabled.
func (s *ClientPluginService) Install(ctx context.Context, id, version string) error {
	return s.p.service.Install(ctx, id, version)
}
