package desktop

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/serverinstall"
)

// latestAppURL is the latest app release's desktop-api.txt (release.yml): a
// line holding the release's version and the desktop API it offers plugins,
// such as "0.4.0 0.1.5". The app has no updater, so this is how it learns
// what an update would offer.
const latestAppURL = "https://github.com/" + serverinstall.ReleaseRepo + "/releases/latest/download/desktop-api.txt"

// AppUpdate is a newer app release whose desktop API would stop plugins that
// run here from working.
type AppUpdate struct {
	Version    string `json:"version"`
	DesktopAPI string `json:"desktopApi"`
	// Plugins are the enabled plugins the release would not support.
	Plugins []UnsupportedPlugin `json:"plugins"`
}

// UnsupportedPlugin is a plugin an app update would stop from running.
type UnsupportedPlugin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Fix is the newest version that works with both this app and the update,
	// to install first, or "" when there is none yet.
	Fix string `json:"fix"`
}

// AppUpdate says what updating the app to its latest release would do to the
// enabled plugins on this computer. It returns nil when this app is the latest
// release (or a development build), or every plugin would still run.
func (s *ClientPluginService) AppUpdate(ctx context.Context) (*AppUpdate, error) {
	if server.ReleaseVersion() == "" {
		return nil, nil
	}
	version, api, err := latestApp(ctx, latestAppURL)
	if err != nil || version == server.ReleaseVersion() {
		return nil, err
	}
	available, err := s.Available(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := s.p.store.State()
	if err != nil {
		return nil, err
	}
	var enabled []*manifest.Manifest
	for id, p := range installed {
		if !p.Enabled {
			continue
		}
		// A plugin whose manifest cannot be read already shows why on the Plugins page.
		if m, err := s.p.store.Manifest(id, p.Version); err == nil {
			enabled = append(enabled, m)
		}
	}
	plugins := unsupportedAfter(api, enabled, available, s.p.host.Incompatibilities)
	if len(plugins) == 0 {
		return nil, nil
	}
	return &AppUpdate{Version: version, DesktopAPI: api, Plugins: plugins}, nil
}

// unsupportedAfter returns the plugins whose desktop API range excludes api,
// the version an app update offers. currently says why the app now cannot run
// a manifest, which a fix must also pass: it is installed before the update.
func unsupportedAfter(api string, enabled []*manifest.Manifest, available catalogue.Catalogue, currently func(*manifest.Manifest) []string) []UnsupportedPlugin {
	after := manifest.Contracts{DesktopAPI: api}
	var out []UnsupportedPlugin
	for _, m := range enabled {
		if len(m.Compatible(after)) == 0 {
			continue
		}
		u := UnsupportedPlugin{ID: m.ID, Name: m.Name}
		// The fix has to run both before and after the app update.
		fix, ok := available.Latest(m.ID, func(candidate *manifest.Manifest) []string {
			if reasons := candidate.Compatible(after); len(reasons) != 0 {
				return reasons
			}
			return currently(candidate)
		})
		if ok {
			u.Fix = fix.Version
		}
		out = append(out, u)
	}
	return out
}

var releaseClient = &http.Client{Timeout: 30 * time.Second}

// latestApp reads the version and desktop API from the desktop-api.txt at url.
func latestApp(ctx context.Context, url string) (version, desktopAPI string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := releaseClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", "", err
	}
	fields := strings.Fields(string(body))
	if len(fields) != 2 {
		return "", "", fmt.Errorf("%s: expected a version and a desktop API version", url)
	}
	return fields[0], fields[1], nil
}

// InstallCompatible installs the newest version of the plugin that this app
// supports and turns it on, in place of an older one the app does not
// support. It is what Install and Update do for a server that needs the plugin.
func (s *ClientPluginService) InstallCompatible(ctx context.Context, id string) error {
	available, err := s.Available(ctx)
	if err != nil {
		return err
	}
	if v, ok := available.Latest(id, s.p.host.Incompatibilities); ok {
		if err := s.Install(ctx, id, v.Version); err != nil {
			return err
		}
		return s.Enable(id)
	}
	return fmt.Errorf("no version of the %s plugin works with this app", id)
}
