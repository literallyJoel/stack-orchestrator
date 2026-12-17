// Package settings stores each plugin's settings (docs/plugins/manifest.md,
// "Settings"): checked against the schema in the plugin's manifest, with the
// properties marked writeOnly (secrets) in the keychain and the rest in
// <appDir>/plugins/settings/<id>.json.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/secret"
	appstore "github.com/literallyJoel/stack-orchestrator/internal/store"
)

// Target names the installation that owns a plugin's settings and secrets.
type Target string

const (
	Server  Target = "server"
	Desktop Target = "client"
)

func (t Target) Keychain(id string) string {
	if t == Desktop {
		return "stack-orchestrator.desktop." + id
	}
	return "stack-orchestrator.plugin." + id
}

// account is where a secret setting is kept; secret names cannot reach it.
func account(property string) string { return "setting:" + property }

var secretName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Store keeps the settings of the plugins in a plugin store.
type Store struct {
	dir     string
	plugins *store.Store
	target  Target

	mu       sync.Mutex // held while settings change
	watchers map[string][]*watcher
}

type watcher struct{ fn func(map[string]any) }

// Open returns the settings of the plugins in plugins, kept under appDir, with
// their secrets in the installation’s keychain.
func Open(appDir string, plugins *store.Store, target Target) *Store {
	return &Store{dir: filepath.Join(appDir, "plugins", "settings"), plugins: plugins, target: target, watchers: map[string][]*watcher{}}
}

// Secret returns the secret the plugin keeps under name, beside its secret
// settings in its keychain service, or nil when it has none.
func (s *Store) Secret(id, name string) (*string, error) {
	if err := checkSecretName(name); err != nil {
		return nil, err
	}
	value, err := keychain.Load(s.target.Keychain(id), name)
	if errors.Is(err, keychain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func (s *Store) SetSecret(id, name, value string) error {
	if err := checkSecretName(name); err != nil {
		return err
	}
	return keychain.Save(s.target.Keychain(id), name, value)
}

func (s *Store) DeleteSecret(id, name string) error {
	if err := checkSecretName(name); err != nil {
		return err
	}
	return keychain.Delete(s.target.Keychain(id), name)
}

func checkSecretName(name string) error {
	if !secretName.MatchString(name) {
		return errors.New("a secret's name is 1 to 64 letters, digits, - and _")
	}
	return nil
}

// Manifest returns the manifest of the plugin's current version.
func (s *Store) Manifest(id string) (*manifest.Manifest, error) {
	return s.plugins.CurrentManifest(id)
}

func (s *Store) schema(id string) (*schemaInfo, error) {
	m, err := s.Manifest(id)
	if err != nil {
		return nil, err
	}
	return parse(m, s.target)
}

// Get returns the plugin's settings with the schema's defaults filled in.
// Secrets are secret.Values, so the result is safe to return to apps; Reveal
// is for the plugin's own connection.
func (s *Store) Get(id string) (map[string]any, error) {
	schema, err := s.schema(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(id, schema)
}

// Set replaces the plugin's settings with values, after filling in defaults,
// and tells the plugin's watchers. A secret left out of values, or sent back as
// the secret.Hidden that Get gave, keeps its stored value; an empty one
// removes it.
func (s *Store) Set(id string, values map[string]any) error {
	schema, err := s.schema(id)
	if err != nil {
		return err
	}
	changed, err := s.save(id, schema, values)
	if err != nil {
		return err
	}
	s.mu.Lock()
	watchers := slices.Clone(s.watchers[id])
	s.mu.Unlock()
	for _, w := range watchers {
		w.fn(changed)
	}
	return nil
}

func (s *Store) save(id string, schema *schemaInfo, values map[string]any) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range values {
		if schema.excluded[name] {
			return nil, fmt.Errorf("%s is not a setting for this installation", name)
		}
	}
	merged := maps.Clone(values)
	if merged == nil {
		merged = map[string]any{}
	}
	for name := range schema.secrets {
		switch v, given := merged[name]; {
		case !given || v == secret.Hidden:
			delete(merged, name)
			stored, err := keychain.Load(s.target.Keychain(id), account(name))
			if err == nil {
				merged[name] = stored
			} else if !errors.Is(err, keychain.ErrNotFound) {
				return nil, err
			}
		case v == "":
			delete(merged, name)
		default:
			if _, ok := v.(string); !ok {
				return nil, fmt.Errorf("%s is a secret and must be text", name)
			}
		}
	}
	schema.fillDefaults(merged)
	if err := schema.compiled.Validate(merged); err != nil {
		return nil, err
	}

	plain := maps.Clone(merged)
	for name := range schema.secrets {
		delete(plain, name)
		var err error
		if v, ok := merged[name]; ok {
			err = keychain.Save(s.target.Keychain(id), account(name), v.(string))
		} else {
			err = keychain.Delete(s.target.Keychain(id), account(name))
		}
		if err != nil {
			return nil, err
		}
	}
	if err := appstore.WriteJSON(s.path(id), plain); err != nil {
		return nil, err
	}
	for name := range schema.secrets {
		if v, ok := merged[name]; ok {
			merged[name] = secret.New(v.(string))
		}
	}
	return merged, nil
}

// The caller holds s.mu.
func (s *Store) load(id string, schema *schemaInfo) (map[string]any, error) {
	values := map[string]any{}
	if err := appstore.ReadJSON(s.path(id), &values); err != nil {
		return nil, err
	}
	for name := range schema.excluded {
		delete(values, name)
	}
	for name := range schema.secrets {
		v, err := keychain.Load(s.target.Keychain(id), account(name))
		if errors.Is(err, keychain.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		values[name] = secret.New(v)
	}
	schema.fillDefaults(values)
	return values, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

// Watch calls fn with the plugin's settings after each Set, until stop is
// called.
func (s *Store) Watch(id string, fn func(map[string]any)) (stop func()) {
	w := &watcher{fn}
	s.mu.Lock()
	s.watchers[id] = append(s.watchers[id], w)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.watchers[id] = slices.DeleteFunc(s.watchers[id], func(x *watcher) bool { return x == w })
	}
}

// Reveal returns a copy of values with each secret as its plain text. Use it
// only to send settings on the plugin's own connection.
func Reveal(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for k, v := range values {
		if sv, ok := v.(secret.Value); ok {
			v = sv.Reveal()
		}
		out[k] = v
	}
	return out
}

// schemaInfo is a manifest's settings schema, compiled, with the parts the
// core reads itself.
type schemaInfo struct {
	compiled *jsonschema.Schema
	// defaults and secrets are by top-level property.
	defaults map[string]any
	secrets  map[string]struct{}
	excluded map[string]bool
}

func parse(m *manifest.Manifest, target Target) (*schemaInfo, error) {
	raw := m.Settings
	if raw == nil {
		raw = json.RawMessage(`{"type": "object", "additionalProperties": false}`)
	}
	compiled, err := manifest.CompileSchema(raw)
	if err != nil {
		return nil, fmt.Errorf("%s settings schema: %w", m.ID, err)
	}
	var props struct {
		Properties map[string]struct {
			Target    Target `json:"target"`
			Default   any    `json:"default"`
			WriteOnly bool   `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, err
	}
	info := &schemaInfo{compiled: compiled, defaults: map[string]any{}, secrets: map[string]struct{}{}, excluded: map[string]bool{}}
	for name, p := range props.Properties {
		switch {
		case p.Target != "" && p.Target != target:
			info.excluded[name] = true
		case p.WriteOnly: // a secret has no default: that would ship one with the plugin
			info.secrets[name] = struct{}{}
		case p.Default != nil:
			info.defaults[name] = p.Default
		}
	}
	compiled.Required = slices.DeleteFunc(compiled.Required, func(name string) bool { return info.excluded[name] })
	return info, nil
}

func (i *schemaInfo) fillDefaults(values map[string]any) {
	for name, d := range i.defaults {
		if _, ok := values[name]; !ok {
			values[name] = d
		}
	}
}
