// Package manifest reads and checks a plugin's plugin.json (docs/plugins/manifest.md).
package manifest

import (
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"path/filepath"
)

// Manifest holds the fields the core reads. Schema-valued fields stay raw JSON:
// the core stores and forwards them, and the plugin validates against them.
type Manifest struct {
	ID              string                     `json:"id"`
	Name            string                     `json:"name"`
	Version         string                     `json:"version"`
	Description     string                     `json:"description"`
	Contracts       Contracts                  `json:"contracts"`
	Capabilities    []string                   `json:"capabilities"`
	Dependencies    Dependencies               `json:"dependencies"`
	Features        []Feature                  `json:"features"`
	Server          *Part                      `json:"server"`
	Desktop         *Part                      `json:"desktop"`
	Methods         []Method                   `json:"methods"`
	Settings        json.RawMessage            `json:"settings"`
	Annotations     map[string]json.RawMessage `json:"annotations"`
	MCP             *MCP                       `json:"mcp"`
	ExtensionPoints []ExtensionPoint           `json:"extensionPoints"`
	Contributes     []Contribution             `json:"contributes"`
	Gates           []Gate                     `json:"gates"`
	Strategy        *Strategy                  `json:"strategy"`
	Transport       *Transport                 `json:"transport"`
	UI              *UI                        `json:"ui"`
}

// Contracts holds a semver range per contract in a manifest, or the concrete
// versions the core provides when passed to Compatible.
type Contracts struct {
	Protocol   string `json:"protocol"`
	CoreAPI    string `json:"coreApi"`
	UISDK      string `json:"uiSdk"`
	DesktopAPI string `json:"desktopApi"`
}

type Dependencies struct {
	Required []Dependency `json:"required"`
	Optional []Dependency `json:"optional"`
}

// Dependency is a plugin a manifest names, with the versions of it that will
// do. In plugin.json it is the plugin's ID, or {id, version}.
type Dependency struct {
	ID string `json:"id"`
	// Version is a semver range; empty allows any version.
	Version string `json:"version,omitempty"`
}

func (d *Dependency) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &d.ID); err == nil {
		return nil
	}
	type plain Dependency // without this method
	return json.Unmarshal(data, (*plain)(d))
}

func (d Dependencies) all() iter.Seq[Dependency] {
	return func(yield func(Dependency) bool) {
		for _, group := range [][]Dependency{d.Required, d.Optional} {
			for _, dep := range group {
				if !yield(dep) {
					return
				}
			}
		}
	}
}

func (d Dependencies) Entry(id string) (Dependency, bool) {
	for dep := range d.all() {
		if dep.ID == id {
			return dep, true
		}
	}
	return Dependency{}, false
}

func (d Dependencies) Lists(id string) bool {
	_, ok := d.Entry(id)
	return ok
}

func IDs(deps []Dependency) []string {
	ids := make([]string, len(deps))
	for i, d := range deps {
		ids[i] = d.ID
	}
	return ids
}

// Feature is a named part of the plugin that works only while other plugins
// run (manifest.md, "Features"). Tools, placements and settings properties
// that belong to it name it in their own `feature`.
type Feature struct {
	ID          string       `json:"id"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	Plugins     []Dependency `json:"plugins"`
}

// Part is a process the plugin runs: its server part, on the server, or its
// desktop part, in the app on the user's computer.
type Part struct {
	Command []string `json:"command"`
	// Methods are the desktop part's, which the plugin's UI calls on this
	// computer. The server part's are the manifest's own Methods.
	Methods []Method `json:"methods"`
}

type Method struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Params      []Param         `json:"params"`
	Result      json.RawMessage `json:"result"`
	// ReadOnly marks a method that changes nothing and is safe for any
	// signed-in user to see.
	ReadOnly bool `json:"readOnly"`
	// A card may share a plugin with a page that reads private data.
	ExcludeFromDashboard bool `json:"excludeFromDashboard,omitempty"`
}

type Param struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
}

type MCP struct {
	Tools []Tool `json:"tools"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input"`
	Badge       string          `json:"badge"`
	// AskFirst is nil when the manifest leaves the default to the badge.
	AskFirst *bool `json:"askFirst"`
	// Feature is the plugin's feature the tool belongs to, if any.
	Feature string `json:"feature,omitempty"`
}

// AsksByDefault says whether the tool's "Ask first" switch starts on: as the
// manifest sets it, or on for a tool that interrupts the user's work.
func (t Tool) AsksByDefault() bool {
	if t.AskFirst != nil {
		return *t.AskFirst
	}
	return t.Badge == "interrupting"
}

type ExtensionPoint struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

type Contribution struct {
	Point   string `json:"point"`
	Version string `json:"version"`
}

// Gate is one of the plugin's gates: the lifecycle point it runs at, its
// timeout in seconds (0 for the default) and the plugins whose gates at the
// same point it runs before or after.
type Gate struct {
	Point   string   `json:"point"`
	Timeout int      `json:"timeout"`
	Before  []string `json:"before"`
	After   []string `json:"after"`
}

// Strategy is the swap strategy the plugin contributes to core.swapStrategy:
// its name in the picker and what a service needs before it is offered there.
type Strategy struct {
	Name     string       `json:"name"`
	Requires Requirements `json:"requires"`
}

// Requirements are what a service's compose configuration must have.
type Requirements struct {
	// Healthcheck is whether the service needs a health check.
	Healthcheck bool `json:"healthcheck"`
	// Label is a label the service must set, such as a proxy's.
	Label string `json:"label"`
}

// Transport is what the transport a desktop part contributes to the app's
// core.transport says about the connections it makes, in a few words for the
// user (docs/plugins/desktop-api.md, "Transports").
type Transport struct {
	Encryption     string `json:"encryption"`
	Authentication string `json:"authentication"`
}

type UI struct {
	Placements []Placement `json:"placements"`
}

type Placement struct {
	ID          string   `json:"id"`
	Slot        string   `json:"slot"`
	Component   string   `json:"component"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Order       *int     `json:"order"`
	Display     string   `json:"display"`
	Columns     int      `json:"columns"`
	When        string   `json:"when"`
	Hosts       []string `json:"hosts"`
	Requires    []string `json:"requires"`
	Category    string   `json:"category"`
	Page        string   `json:"page"`
	// Icon and Accent style a nav.item or settings.category. The schema
	// lists the values each may take.
	Icon   string `json:"icon"`
	Accent string `json:"accent"`
	// Feature is the plugin's feature the placement belongs to, if any.
	Feature string `json:"feature,omitempty"`
	// Method is the method an overlay.source placement calls: the app offers
	// the source only to roles that may call it.
	Method string `json:"method,omitempty"`
}

// Load reads and checks dir/plugin.json.
func Load(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json")) // #nosec G304 -- dir is a plugin folder the core chose.
	if err != nil {
		return nil, err
	}
	m, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "plugin.json"), err)
	}
	return m, nil
}

// Parse checks data against the manifest schema, then against the rules the
// schema cannot express (Validate).
func Parse(data []byte) (*Manifest, error) {
	if err := validateSchema(data); err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}
