package server

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
)

func (s *PluginService) download(ctx context.Context, c catalogue.Catalogue, id, version string, prepare func(*manifest.Manifest) error) error {
	archive, err := c.Find(id, version, catalogue.Platform)
	if err != nil {
		return err
	}
	path, err := catalogue.Download(ctx, archive.URL)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	_, _, err = s.store.Install(path, archive.SHA256, func(m *manifest.Manifest) error {
		if m.ID != id || m.Version != version {
			return fmt.Errorf("expected %s %s, archive contains %s %s", id, version, m.ID, m.Version)
		}
		return prepare(m)
	})
	return err
}

func (s *PluginService) prepare(ctx context.Context, c catalogue.Catalogue, m *manifest.Manifest) error {
	if s.requireServer == nil && m.Desktop != nil && m.Server == nil {
		return fmt.Errorf("%s is a desktop plugin. Install it in the desktop app under Settings → Plugins", m.Name)
	}
	// A version we cannot run must never replace a working one.
	if reasons := s.host.Incompatibilities(m); len(reasons) != 0 {
		return fmt.Errorf("%s %s cannot run here: %s", m.ID, m.Version, strings.Join(reasons, ", "))
	}
	// Only a first install enables dependencies. Updates respect later choices to disable them.
	if len(m.Dependencies.Required) == 0 {
		return nil
	}
	st, err := s.store.State()
	if err != nil || st[m.ID].Version != "" {
		return err
	}
	if s.requireServer != nil {
		return s.requireServer(ctx, manifest.IDs(m.Dependencies.Required))
	}
	return s.ensure(ctx, c, m.ID, manifest.IDs(m.Dependencies.Required))
}

// EnsureDependencies installs and enables the server requirements of a new
// desktop plugin. The desktop store never runs server processes itself.
func (s *PluginService) EnsureDependencies(ctx context.Context, ids []string) error {
	return s.ensure(ctx, catalogue.Catalogue{}, "", ids)
}

// Resolve dependencies before their consumers. Fetch the catalogue only
// when a requirement is missing, so local installations work offline.
func (s *PluginService) ensure(ctx context.Context, c catalogue.Catalogue, root string, ids []string) error {
	st, err := s.store.State()
	if err != nil {
		return err
	}
	visiting := map[string]bool{root: true}
	resolved := map[string]bool{}
	var order []string
	var visit func(string) error
	check := func(m *manifest.Manifest) error {
		if m.Server == nil {
			return fmt.Errorf("%s has no server part", m.ID)
		}
		if reasons := s.host.Incompatibilities(m); len(reasons) != 0 {
			return fmt.Errorf("%s: %s", m.ID, strings.Join(reasons, ", "))
		}
		for _, dep := range m.Dependencies.Required {
			if err := visit(dep.ID); err != nil {
				return err
			}
		}
		return nil
	}
	visit = func(id string) error {
		if visiting[id] {
			return fmt.Errorf("required dependencies form a cycle at %s", id)
		}
		if resolved[id] {
			return nil
		}
		visiting[id] = true
		if p, ok := st[id]; ok {
			m, err := s.store.Manifest(id, p.Version)
			if err != nil {
				return err
			}
			if err := check(m); err != nil {
				return err
			}
		} else {
			if c.Plugins == nil {
				c, err = s.Available(ctx)
				if err != nil {
					return fmt.Errorf("required plugin %s is not installed, and the catalogue could not be read: %w", id, err)
				}
			}
			v, ok := c.Latest(id, s.host.Incompatibilities)
			if !ok {
				return fmt.Errorf("no compatible release of required plugin %s for %s", id, catalogue.Platform)
			}
			if err := s.download(ctx, c, id, v.Version, check); err != nil {
				return err
			}
		}
		delete(visiting, id)
		resolved[id] = true
		if !st[id].Enabled {
			order = append(order, id)
		}
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return err
		}
	}
	for _, id := range order {
		if err := s.Enable(id); err != nil {
			return err
		}
	}
	return nil
}
