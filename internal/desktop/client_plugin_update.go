package desktop

import (
	"context"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/release"
)

// AppUpdate is an app release whose desktop API would stop plugins that run
// here from working.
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

// AppUpdate says what updating the app to its release version, such as 1.4.0,
// would do to the enabled plugins on this computer. It returns nil when every
// plugin would still run.
func (s *ClientPluginService) AppUpdate(ctx context.Context, version string) (*AppUpdate, error) {
	version = strings.TrimPrefix(version, "v")
	api, err := release.GitHub.DesktopAPI(ctx, release.Tag(version))
	if err != nil {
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
