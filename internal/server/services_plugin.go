package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/release"
)

type PluginService struct {
	d        *Deps
	store    *store.Store
	host     *host.Supervisor
	settings *settings.Store
	// catalogueURL is where the catalogue is read from; tests point it at a
	// local server.
	catalogueURL string
	// Desktop parts depend on plugins on the connected server.
	requireServer func(context.Context, []string) error
}

// NewPluginService returns PluginService's methods over another plugin store
// and its supervisor: the desktop app's, for the plugins on its own computer.
// Pick, which keeps its choice in the server's workspace, is not for those.
func NewPluginService(st *store.Store, sup *host.Supervisor, ps *settings.Store, catalogueURL string, requireServer func(context.Context, []string) error) *PluginService {
	return &PluginService{store: st, host: sup, settings: ps, catalogueURL: catalogueURL, requireServer: requireServer}
}

// Available lists catalogue versions for this installation.
func (s *PluginService) Available(ctx context.Context) (catalogue.Catalogue, error) {
	c, err := catalogue.Fetch(ctx, s.catalogueURL)
	if err != nil {
		return c, err
	}
	for id, versions := range c.Plugins {
		c.Plugins[id] = slices.DeleteFunc(versions, func(v catalogue.Version) bool {
			if s.requireServer == nil {
				// Every server part declares coreApi. A UI-only plugin
				// can also be installed on a server without an executable.
				return v.Desktop && v.Contracts.CoreAPI == ""
			}
			_, built := v.Archives[catalogue.Platform]
			return !v.Desktop || !built
		})
		if len(c.Plugins[id]) == 0 {
			delete(c.Plugins, id)
		}
	}
	return c, nil
}

// PluginOffer is the newest compatible version to install. From is empty
// for a new install and the installed version for an update.
type PluginOffer struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	From        string   `json:"from"`
	Version     string   `json:"version"`
	URL         string   `json:"url"`
	Transport   bool     `json:"transport,omitempty"`
	Required    []string `json:"required,omitempty"`
}

// Offers reads the catalogue once for the whole Plugins page.
func (s *PluginService) Offers(ctx context.Context) (map[string]PluginOffer, error) {
	c, err := s.Available(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := s.store.State()
	if err != nil {
		return nil, err
	}
	offers := make(map[string]PluginOffer)
	for id := range c.Plugins {
		v, ok := c.Latest(id, s.host.Incompatibilities)
		if !ok {
			continue
		}
		from := installed[id].Version
		if from != "" {
			if newer, err := release.Newer(v.Version, from); err != nil || !newer {
				continue
			}
		}
		offers[id] = PluginOffer{
			Name: v.Name, Description: v.Description, From: from, Version: v.Version,
			Transport: v.Transport, Required: manifest.IDs(v.Required),
			URL: release.GitHub.PageURL(release.PluginTag(id, v.Version)),
		}
	}
	return offers, nil
}

// Install downloads a plugin version built for this server, checks it against
// the catalogue's SHA-256 and installs it. The plugin becomes the current
// version, and an enabled plugin restarts on it; a disabled one stays off.
func (s *PluginService) Install(ctx context.Context, id, version string) error {
	c, err := s.Available(ctx)
	if err != nil {
		return err
	}
	err = s.download(ctx, c, id, version, func(m *manifest.Manifest) error {
		return s.prepare(ctx, c, m)
	})
	if err != nil {
		return err
	}
	return s.Restart(id)
}

// PluginInfo is an installed plugin as the Plugins page shows it.
type PluginInfo struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Version     string     `json:"version"`
	Description string     `json:"description"`
	Enabled     bool       `json:"enabled"`
	State       host.State `json:"state"`
	// Message says why the plugin crashed or was refused.
	Message string `json:"message"`
	// Incompatible says why this server cannot run the plugin; it is empty
	// when it can.
	Incompatible []string `json:"incompatible"`
	// CanRollback is whether a previous version is kept.
	CanRollback bool                 `json:"canRollback"`
	Placements  []manifest.Placement `json:"placements"`
	// Tools, Dependencies and Settings are what the Plugins page shows before
	// the plugin is enabled and in its settings form.
	Tools        []PluginTool          `json:"tools"`
	Dependencies manifest.Dependencies `json:"dependencies"`
	// Settings is the plugin's settings JSON Schema, or null.
	Settings json.RawMessage `json:"settings"`
	// Features are the plugin's features and whether each is available. Its
	// placements, tools and settings properties name the one they belong to.
	Features []host.Feature `json:"features"`
}

// PluginTool is an MCP tool a plugin declares, with its default for "Ask first".
type PluginTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Badge       string `json:"badge"`
	AskFirst    bool   `json:"askFirst"`
	Feature     string `json:"feature,omitempty"`
}

func (s *PluginService) List(ctx context.Context) ([]PluginInfo, error) {
	installed, err := s.store.State()
	if err != nil {
		return nil, err
	}
	states := s.host.States()
	features := s.host.FeaturesFor(installed)
	list := make([]PluginInfo, 0, len(installed))
	for _, id := range slices.Sorted(maps.Keys(installed)) {
		p := installed[id]
		info := PluginInfo{ID: id, Name: id, Version: p.Version, Enabled: p.Enabled, State: host.Stopped,
			Incompatible: []string{}, CanRollback: p.Previous != "", Placements: []manifest.Placement{}, Tools: []PluginTool{},
			Dependencies: manifest.Dependencies{Required: []manifest.Dependency{}, Optional: []manifest.Dependency{}}, Features: []host.Feature{}}
		if st, ok := states[id]; ok {
			info.State, info.Message = st.State, st.Message
		}
		m, err := s.store.Manifest(id, p.Version)
		if err != nil {
			info.Incompatible = []string{err.Error()}
		} else {
			info.Name, info.Description = m.Name, m.Description
			info.Incompatible = append(info.Incompatible, s.host.Incompatibilities(m)...)
			if m.UI != nil {
				info.Placements = append(info.Placements, s.drawable(ctx, id, m.UI.Placements)...)
			}
			if m.MCP != nil {
				for _, t := range m.MCP.Tools {
					info.Tools = append(info.Tools, PluginTool{Name: t.Name, Description: t.Description, Badge: t.Badge, AskFirst: t.AsksByDefault(), Feature: t.Feature})
				}
			}
			info.Dependencies.Required = append(info.Dependencies.Required, m.Dependencies.Required...)
			info.Dependencies.Optional = append(info.Dependencies.Optional, m.Dependencies.Optional...)
			info.Settings = m.Settings
			info.Features = features(m)
		}
		list = append(list, info)
	}
	return list, nil
}

// drawable drops the placements whose `when` setting of the plugin is not on,
// and for a browser in dashboard-only mode, a card it may not load.
func (s *PluginService) drawable(ctx context.Context, id string, placements []manifest.Placement) []manifest.Placement {
	var values map[string]any
	if slices.ContainsFunc(placements, func(p manifest.Placement) bool { return p.When != "" }) {
		// Settings can require a keychain lookup. A failed read hides conditional placements.
		if settings, err := s.settings.Get(id); err == nil {
			values = settings
		}
	}
	cards, dashboardOnly := dashboardCardsOf(ctx)
	return slices.DeleteFunc(slices.Clone(placements), func(p manifest.Placement) bool {
		return p.When != "" && values[p.When] != true || dashboardOnly && p.Slot == "dashboard.card" && !hasCard(cards, id)
	})
}

// Enable turns the plugin on and starts it, unless a required dependency is
// installed at a version outside its range.
func (s *PluginService) Enable(id string) error {
	m, err := s.store.CurrentManifest(id)
	if err != nil {
		return err
	}
	unmet, err := s.host.UnmetVersions(m)
	if err != nil {
		return err
	}
	if len(unmet) > 0 {
		return errors.New(strings.Join(unmet, "; "))
	}
	return s.host.Enable(id)
}

func (s *PluginService) Disable(id string) error { return s.host.Disable(id) }

// Dependents lists what stops working in each enabled plugin that depends on
// the plugin, for a warning before it is disabled.
func (s *PluginService) Dependents(id string) ([]host.Dependent, error) {
	installed, err := s.store.State()
	if err != nil {
		return nil, err
	}
	var manifests []*manifest.Manifest
	for other, p := range installed {
		if !p.Enabled || other == id {
			continue
		}
		// A plugin whose manifest cannot be read never runs, so loses nothing.
		if m, err := s.store.Manifest(other, p.Version); err == nil {
			manifests = append(manifests, m)
		}
	}
	return host.Dependents(id, manifests), nil
}

// Pick chooses the plugin that fills an exclusive extension point. An empty
// plugin goes back to the default of the point's owner.
func (s *PluginService) Pick(point, plugin string) error {
	if plugin != "" {
		m, err := s.settings.Manifest(plugin)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(m.Contributes, func(c manifest.Contribution) bool { return c.Point == point }) {
			return fmt.Errorf("%s does not contribute to %s", plugin, point)
		}
	}
	root, err := s.d.root()
	if err != nil {
		return err
	}
	return s.d.settingsChanged(s.d.updateSettings(root, func(set *config.Settings) error {
		if plugin == "" {
			delete(set.Picks, point)
			return nil
		}
		if set.Picks == nil {
			set.Picks = map[string]string{}
		}
		set.Picks[point] = plugin
		return nil
	}))
}

// pick returns the plugin the user picked for an exclusive extension point,
// or "" when there is none, as before a workspace is chosen.
func (d *Deps) pick(point string) (string, error) {
	root, err := config.ReadWorkspace(d.AppDir)
	if err != nil || root == "" {
		return "", err
	}
	set, err := config.LoadSettings(root)
	return set.Picks[point], err
}

// InstallFile installs a plugin archive from a file on the server, as Install
// does.
func (s *PluginService) InstallFile(path string) error {
	id, _, err := s.store.InstallFile(path, func(m *manifest.Manifest) error {
		return s.prepare(context.Background(), catalogue.Catalogue{}, m)
	})
	if err != nil {
		return err
	}
	return s.Restart(id)
}

// Restart stops an enabled plugin and starts it again on its current version,
// which applies a new version and settings the plugin reads only as it starts.
// A disabled plugin stays off.
func (s *PluginService) Restart(id string) error { return s.host.Restart(id) }

// Remove stops the plugin and deletes it, with its previous version.
func (s *PluginService) Remove(id string) error {
	if err := s.host.Remove(id); err != nil {
		return err
	}
	return s.store.Remove(id)
}

// Rollback makes the plugin's previous version current, restarting the plugin
// if it is enabled.
func (s *PluginService) Rollback(id string) error {
	installed, err := s.store.State()
	if err != nil {
		return err
	}
	if !installed[id].Enabled {
		return s.store.Rollback(id)
	}
	if err := s.host.Disable(id); err != nil {
		return err
	}
	if err := s.store.Rollback(id); err != nil {
		return errors.Join(err, s.host.Enable(id))
	}
	return s.host.Enable(id)
}

// Logs returns the last lines the plugin wrote, up to 1,000.
func (s *PluginService) Logs(id string, lines int) []string { return s.host.Logs(id, lines) }

// Bundle returns the current version's UI chunks, as a map from each chunk's
// stable name to its SHA-256, and nothing for a plugin without a UI.
func (s *PluginService) Bundle(id string) (map[string]string, error) {
	data, err := s.store.ReadCurrentFile(id, "ui/chunks.json")
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	chunks := map[string]string{}
	return chunks, json.Unmarshal(data, &chunks)
}

// Settings returns the plugin's settings, with each secret that is set as
// "[hidden]" and each one that is not left out.
func (s *PluginService) Settings(id string) (map[string]any, error) { return s.settings.Get(id) }

// SetSettings replaces the plugin's settings after checking them against its
// manifest, and sends them to the plugin if it is running. A secret left out,
// or sent back as "[hidden]", keeps its stored value; an empty one removes it.
func (s *PluginService) SetSettings(id string, values map[string]any) error {
	return s.settings.Set(id, values)
}

// Chunk returns a chunk of the current version's UI bundle by the SHA-256
// Bundle lists for it. The bundle keeps each chunk as ui/<sha256>.
func (s *PluginService) Chunk(id, hash string) ([]byte, error) {
	return s.store.ReadCurrentFile(id, "ui/"+hash)
}
