package host

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
)

// Picks returns the plugin the user picked for an exclusive extension point,
// or "" when they have not picked one.
type Picks func(point string) (string, error)

// TransportPoint is the app's extension point for the transports that reach
// servers (docs/plugins/desktop-api.md, "Transports").
const TransportPoint = "core.transport"

// corePoints are the extension points the host running this part owns, named
// core.*: the server's for server parts, the app's for desktop parts.
func (p Part) corePoints() []manifest.ExtensionPoint {
	if p == DesktopPart {
		// Each saved server names its transport, in place of a pick.
		return []manifest.ExtensionPoint{{Name: TransportPoint, Kind: "exclusive", Version: "0.1.0"}}
	}
	return []manifest.ExtensionPoint{
		{Name: logging.Point, Kind: "additive", Version: "0.1.0"},
		// Gates (docs/plugins/core-api.md, "Gates"; internal/gates).
		{Name: "core.gate", Kind: "additive", Version: "0.1.0"},
		// Swap strategies (core-api.md, "Swap strategies"; internal/strategy).
		{Name: "core.swapStrategy", Kind: "exclusive", Version: "0.1.0"},
	}
}

// contributors returns the running plugins the calling owner should call for
// one of its points (core API points.contributors).
func (s *Supervisor) contributors(ctx context.Context, point string) ([]string, error) {
	return s.contributorsFor(identity.CallerFrom(ctx).PluginID(), point)
}

// Contributors returns the running plugins the core should call for one of
// its own points, as points.contributors does for a plugin's.
func (s *Supervisor) Contributors(point string) ([]string, error) {
	return s.contributorsFor("", point)
}

// contributorsFor returns the running plugins owner should call for one of
// its points: every compatible contributor of an additive point, and the
// user's pick for an exclusive one. With nothing picked, the list is empty and
// the owner's default applies. The core is the owner "". The core keeps the
// picks for its own exclusive points with what they apply to, such as a
// stack's services, so for those it gets every compatible contributor.
func (s *Supervisor) contributorsFor(owner, point string) ([]string, error) {
	p, err := s.ownedPoint(owner, point)
	if err != nil {
		return nil, err
	}
	version, err := semver.NewVersion(p.Version)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	ids := []string{}
	for id, l := range s.live {
		if contributes(l.m, point, version) {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	slices.Sort(ids)
	if p.Kind != "exclusive" || owner == "" {
		return ids, nil
	}
	pick, err := s.picks(point)
	if err != nil || pick == "" {
		return []string{}, err
	}
	// A pick that cannot serve the point is the user's to resolve, so the
	// owner is told rather than falling back to its default.
	if !slices.Contains(ids, pick) {
		return nil, fmt.Errorf("%s is picked for %s but is not running or does not support version %s", pick, point, p.Version)
	}
	return []string{pick}, nil
}

// callContributor delivers one of the calling owner's point calls (core API
// points.call).
func (s *Supervisor) callContributor(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error) {
	return s.callContributorFor(ctx, identity.CallerFrom(ctx).PluginID(), plugin, method, args)
}

// CallContributor delivers one of the core's own point calls to a contributor
// that Contributors lists, as points.call does for a plugin's.
func (s *Supervisor) CallContributor(ctx context.Context, plugin, method string, args []json.RawMessage) (json.RawMessage, error) {
	return s.callContributorFor(ctx, "", plugin, method, args)
}

// callContributorFor delivers one of owner's point calls, named
// "<point>.<Call>", to a contributor that contributorsFor lists.
func (s *Supervisor) callContributorFor(ctx context.Context, owner, plugin, method string, args []json.RawMessage) (json.RawMessage, error) {
	point := method[:max(strings.LastIndex(method, "."), 0)]
	ids, err := s.contributorsFor(owner, point)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ids, plugin) {
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s is not a contributor of %s to call", plugin, point)}
	}
	s.mu.Lock()
	target := s.live[plugin]
	s.mu.Unlock()
	if target == nil {
		return nil, &rpc.Error{Code: rpc.CodeNotRunning, Message: plugin + " is not running"}
	}
	return target.call(ctx, method, args)
}

// ownedPoint returns owner's definition of point, from the host's own points
// when the owner is the core ("").
func (s *Supervisor) ownedPoint(owner, point string) (manifest.ExtensionPoint, error) {
	points := s.part.corePoints()
	if owner != "" {
		s.mu.Lock()
		l := s.live[owner]
		s.mu.Unlock()
		points = nil
		if l != nil {
			points = l.m.ExtensionPoints
		}
	}
	if i := slices.IndexFunc(points, func(p manifest.ExtensionPoint) bool { return p.Name == point }); i >= 0 {
		return points[i], nil
	}
	return manifest.ExtensionPoint{}, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s does not own the extension point %s", cmp.Or(owner, "the core"), point)}
}

// contributes reports whether m fills point with a range that allows the
// point's version.
func contributes(m *manifest.Manifest, point string, version *semver.Version) bool {
	return slices.ContainsFunc(m.Contributes, func(c manifest.Contribution) bool {
		r, err := semver.NewConstraint(c.Version)
		return c.Point == point && err == nil && r.Check(version)
	})
}

// Dependent is a plugin that loses something when a plugin it depends on is
// disabled.
type Dependent struct {
	Plugin string `json:"plugin"`
	// Required is whether the dependency is required, so the plugin stops.
	Required bool `json:"required"`
	// Contributions are the disabled plugin's extension points and UI slots
	// that this plugin fills, which stop working.
	Contributions []string `json:"contributions"`
}

// Dependents lists, for each of manifests that depends on the plugin id, what
// stops working in it when id is disabled.
func Dependents(id string, manifests []*manifest.Manifest) []Dependent {
	owned := func(name string) bool { return strings.HasPrefix(name, id+".") }
	out := []Dependent{}
	for _, m := range manifests {
		if !m.Dependencies.Lists(id) {
			continue
		}
		d := Dependent{Plugin: m.ID, Required: slices.Contains(manifest.IDs(m.Dependencies.Required), id), Contributions: []string{}}
		for _, c := range m.Contributes {
			if owned(c.Point) {
				d.Contributions = append(d.Contributions, c.Point)
			}
		}
		if m.UI != nil {
			for _, p := range m.UI.Placements {
				if owned(p.Slot) && !slices.Contains(d.Contributions, p.Slot) {
					d.Contributions = append(d.Contributions, p.Slot)
				}
			}
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Dependent) int { return strings.Compare(a.Plugin, b.Plugin) })
	return out
}
