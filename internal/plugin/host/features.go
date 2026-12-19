package host

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/Masterminds/semver/v3"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

const FeaturesEvent = protocol.FeaturesEvent

type Feature = protocol.Feature
type Missing = protocol.Missing

// FeatureLookup evaluates all manifests in one list, tool query or delivery
// batch against the same installed versions and running dependencies.
type FeatureLookup func(*manifest.Manifest) []Feature

func (s *Supervisor) FeatureLookup() FeatureLookup {
	// Most plugins have no features. Avoid reading the installation file at
	// all when no manifest in this batch needs it.
	snapshot := sync.OnceValue(func() FeatureLookup {
		var installed store.State
		if s.part == ServerPart {
			var err error
			installed, err = s.store.State()
			if err != nil {
				s.log.Warn("Plugin features read as off", "err", err)
				installed = nil
			}
		}
		return s.FeaturesFor(installed)
	})
	return func(m *manifest.Manifest) []Feature {
		if len(m.Features) == 0 {
			return []Feature{}
		}
		return snapshot()(m)
	}
}

// FeaturesFor reuses the installation snapshot already read by the caller.
// The desktop only knows which server plugins are running.
func (s *Supervisor) FeaturesFor(installed store.State) FeatureLookup {
	s.mu.Lock()
	running := maps.Clone(s.available)
	s.mu.Unlock()
	return func(m *manifest.Manifest) []Feature {
		out := make([]Feature, 0, len(m.Features))
		for _, f := range m.Features {
			feature := Feature{ID: f.ID, Label: f.Label, Description: f.Description, Missing: []Missing{}}
			for _, need := range f.Plugins {
				dep, _ := m.Dependencies.Entry(need.ID)
				var reason string
				switch {
				case s.part == ServerPart:
					reason = unavailable(installed[need.ID], running[need.ID], need.Version, dep.Version)
				case !running[need.ID]:
					reason = "not running on the server"
				}
				if reason != "" {
					feature.Missing = append(feature.Missing, Missing{Plugin: need.ID, Reason: reason})
				}
			}
			feature.Available = len(feature.Missing) == 0
			out = append(out, feature)
		}
		return out
	}
}

// unavailable says why an installed plugin p, needed at versions in ranges,
// is not available, or returns "" when it is. A plugin that is not installed
// is the zero Plugin.
func unavailable(p store.Plugin, running bool, ranges ...string) string {
	switch {
	case p.Version == "":
		return "not installed"
	case !p.Enabled:
		return "disabled"
	}
	for _, r := range ranges {
		if reason := outOfRange(r, p.Version); reason != "" {
			return reason
		}
	}
	if !running {
		return "stopped"
	}
	return ""
}

// outOfRange says which version is needed when version is outside the semver
// range want, or returns "" when it is in it or want is empty.
func outOfRange(want, version string) string {
	if want == "" {
		return ""
	}
	r, err := semver.NewConstraint(want)
	v, verr := semver.NewVersion(version)
	if err != nil || verr != nil || !r.Check(v) {
		return fmt.Sprintf("version %s needed, %s installed", want, version)
	}
	return ""
}

// UnmetVersions says which of the plugin's required dependencies are
// installed at a version outside their range, which keeps it from being
// enabled. One that is not installed is left to the install that brings it in.
func (s *Supervisor) UnmetVersions(m *manifest.Manifest) ([]string, error) {
	installed, err := s.store.State()
	if err != nil {
		return nil, err
	}
	var reasons []string
	for _, d := range m.Dependencies.Required {
		if p, ok := installed[d.ID]; ok {
			if reason := outOfRange(d.Version, p.Version); reason != "" {
				reasons = append(reasons, fmt.Sprintf("%s needs %s %s", m.ID, d.ID, reason))
			}
		}
	}
	return reasons, nil
}

func (s *Supervisor) sendFeatures() {
	if s.part != ServerPart {
		return
	}
	s.featuresMu.Lock()
	defer s.featuresMu.Unlock()
	s.mu.Lock()
	running := slices.Collect(maps.Values(s.live))
	s.mu.Unlock()
	lookup := s.FeatureLookup()
	for _, l := range running {
		if len(l.m.Features) > 0 {
			s.notifyFeatures(l, lookup(l.m))
		}
	}
}

// featuresMu orders the initial snapshot and subsequent availability changes.
// Keep the last successfully delivered snapshot if the peer cannot receive it.
func (s *Supervisor) notifyFeatures(l *live, features []Feature) {
	// The declarations belong to this process's immutable manifest. A
	// dependency can change from absent to disabled while still unavailable.
	if slices.EqualFunc(features, l.features, func(a, b Feature) bool {
		return a.Available == b.Available && slices.Equal(a.Missing, b.Missing)
	}) {
		return
	}
	if err := l.peer.Send(FeaturesEvent, features); err != nil {
		s.log.Warn("Could not send plugin features", "plugin", l.m.ID, "err", err)
		return
	}
	l.features = features
}

// goLive records the plugin as running, first telling a plugin with features
// which are available, so it knows before any call reaches it.
func (s *Supervisor) goLive(l *live) {
	if s.part == ServerPart && len(l.m.Features) > 0 {
		s.featuresMu.Lock()
		defer s.featuresMu.Unlock()
		s.notifyFeatures(l, s.FeatureLookup()(l.m))
	}
	s.setLive(l.m.ID, l)
}

// callerManifest returns the manifest of the running plugin that made the call.
func (s *Supervisor) callerManifest(ctx context.Context) (*manifest.Manifest, error) {
	id := identity.CallerFrom(ctx).PluginID()
	s.mu.Lock()
	l := s.live[id]
	s.mu.Unlock()
	if l == nil {
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: "only a running plugin may ask"}
	}
	return l.m, nil
}

// ownFeatures returns the calling plugin's features (core API plugins.features).
func (s *Supervisor) ownFeatures(ctx context.Context) ([]Feature, error) {
	m, err := s.callerManifest(ctx)
	if err != nil {
		return nil, err
	}
	return s.FeatureLookup()(m), nil
}

// dependencyStates returns the state of each plugin named, all of which the
// calling plugin must list in dependencies (core API plugins.state). One that
// is not installed or not enabled is stopped, with that as its message.
func (s *Supervisor) dependencyStates(ctx context.Context, ids []string) ([]Status, error) {
	m, err := s.callerManifest(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := s.store.State()
	if err != nil {
		return nil, err
	}
	states := s.States()
	out := make([]Status, 0, len(ids))
	for _, id := range ids {
		if !m.Dependencies.Lists(id) {
			return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s has not declared a dependency on %s", m.ID, id)}
		}
		st, ok := states[id]
		if !ok {
			st = Status{Plugin: id, State: Stopped}
		}
		switch p, ok := installed[id]; {
		case !ok:
			st = Status{Plugin: id, State: Stopped, Message: "not installed"}
		case !p.Enabled:
			st = Status{Plugin: id, State: Stopped, Message: "disabled"}
		}
		out = append(out, st)
	}
	return out, nil
}
