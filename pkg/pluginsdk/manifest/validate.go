package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/literallyJoel/stack-orchestrator/docs/plugins"
)

const schemaURL = "https://github.com/literallyJoel/stack-orchestrator/docs/plugins/manifest.schema.json"

var compileSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(plugins.ManifestSchema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, err
	}
	return c.Compile(schemaURL)
})

func validateSchema(data []byte) error {
	schema, err := compileSchema()
	if err != nil {
		return fmt.Errorf("manifest schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return schema.Validate(doc)
}

// Slots the app defines, as listed in manifest.schema.json. Any other slot
// with a dot is `<owner>.<name>`, defined by another plugin.
var coreSlots = []string{
	"repos.actions", "repo.actions", "worktree.actions", "overlay.actions", "service.actions", "service.logs", "stack.actions",
	"repo.badges", "overlay.badges", "overlay.source", "settings.category", "settings.section", "setup.step",
	"nav.item", "nav.header", "page", "background", "dashboard.card", "connection.targetForm",
}

var appCategories = []string{"appearance", "workspace", "editor", "handoffs", "agents"}

// pluginCategory puts a settings.section in the plugin's own card on the
// Plugins page, in place of the generic settings form.
const pluginCategory = "plugin"

// Validate checks the rules the schema cannot express (manifest.md, "Rules
// outside the schema"). It assumes the manifest passed the schema.
func (m *Manifest) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	owned := func(kind, name string) {
		if !strings.HasPrefix(name, m.ID+".") {
			add("%s %q must start with the plugin id %q and a dot", kind, name, m.ID)
		}
	}
	// listed reports whether a name's owner (the part before the dot) is a
	// dependency; a plugin's own names and the core's need no listing.
	listed := func(name string) bool {
		owner, _, _ := strings.Cut(name, ".")
		return owner == m.ID || owner == "core" || m.Dependencies.Lists(owner)
	}

	// One namespace for both parts' methods, so a UI call names one part.
	methods := m.Methods
	if m.Desktop != nil {
		methods = append(slices.Clip(methods), m.Desktop.Methods...)
	}
	seen := map[string]bool{}
	for _, method := range methods {
		owned("method", method.Name)
		if seen[method.Name] {
			add("method %q is listed twice", method.Name)
		}
		seen[method.Name] = true
	}
	if m.MCP != nil {
		for _, tool := range m.MCP.Tools {
			owned("tool", tool.Name)
			if seen[tool.Name] {
				add("tool %q is listed twice", tool.Name)
			}
			seen[tool.Name] = true
		}
	}
	for key := range m.Annotations {
		owned("annotation key", key)
	}
	for _, point := range m.ExtensionPoints {
		owned("extension point", point.Name)
	}

	for _, c := range m.Contributes {
		if !listed(c.Point) {
			add("contributes to %q, whose owner is not in dependencies", c.Point)
		}
		checkRange(&errs, "contributes "+c.Point, c.Version)
	}

	gatePoints := map[string]bool{}
	for _, g := range m.Gates {
		if gatePoints[g.Point] {
			add("has two gates at %q", g.Point)
		}
		gatePoints[g.Point] = true
	}

	for d := range m.Dependencies.all() {
		checkRange(&errs, "dependency "+d.ID, d.Version)
	}
	m.validateFeatures(&errs)

	for _, c := range m.Contracts.requirements(Contracts{}) {
		checkRange(&errs, "contracts."+c.name, c.want)
	}

	if m.UI != nil {
		m.validatePlacements(&errs, listed, methods)
	}
	return errors.Join(errs...)
}

func (m *Manifest) validatePlacements(errs *[]error, listed func(string) bool, methods []Method) {
	add := func(format string, args ...any) { *errs = append(*errs, fmt.Errorf(format, args...)) }
	slotsByID := map[string]string{}
	for _, p := range m.UI.Placements {
		if _, dup := slotsByID[p.ID]; dup {
			add("placement id %q is used twice", p.ID)
		}
		slotsByID[p.ID] = p.Slot
	}
	for _, p := range m.UI.Placements {
		if strings.Contains(p.Slot, ".") && !slices.Contains(coreSlots, p.Slot) && !listed(p.Slot) {
			add("placement %q uses slot %q, whose owner is not in dependencies", p.ID, p.Slot)
		}
		switch {
		case p.Method != "" && !slices.ContainsFunc(methods, func(method Method) bool { return method.Name == p.Method }):
			add("placement %q needs method %q, which the plugin does not list", p.ID, p.Method)
		case (p.Slot == "nav.item" || p.Slot == "service.logs") && slotsByID[p.Page] != "page":
			add("placement %q opens page %q, which is not a page placement", p.ID, p.Page)
		case p.Slot == "settings.category" && (p.ID == pluginCategory || slices.Contains(appCategories, p.ID)):
			// A section's category is read as one of these first, so the plugin's own category would get no sections.
			add("settings.category %q has the name of an app category or %q; pick another id", p.ID, pluginCategory)
		case p.Slot == "settings.section" && p.Category != pluginCategory && !slices.Contains(appCategories, p.Category) && slotsByID[p.Category] != "settings.category":
			add("placement %q has category %q, which is neither an app category, %q nor a settings.category placement", p.ID, p.Category, pluginCategory)
		}
	}
}

// validateFeatures checks that each feature names only dependencies, and that
// each feature a tool, placement or settings property names is declared.
func (m *Manifest) validateFeatures(errs *[]error) {
	add := func(format string, args ...any) { *errs = append(*errs, fmt.Errorf(format, args...)) }
	declared := map[string]bool{}
	for _, f := range m.Features {
		if declared[f.ID] {
			add("feature %q is declared twice", f.ID)
		}
		declared[f.ID] = true
		for _, p := range f.Plugins {
			if !m.Dependencies.Lists(p.ID) {
				add("feature %q needs %q, which is not in dependencies", f.ID, p.ID)
			}
			checkRange(errs, "feature "+f.ID+" plugin "+p.ID, p.Version)
		}
	}
	check := func(kind, name, feature string) {
		if feature != "" && !declared[feature] {
			add("%s %q names feature %q, which is not declared", kind, name, feature)
		}
	}
	if m.MCP != nil {
		for _, t := range m.MCP.Tools {
			check("tool", t.Name, t.Feature)
		}
	}
	if m.UI != nil {
		for _, p := range m.UI.Placements {
			check("placement", p.ID, p.Feature)
		}
	}
	if len(m.Settings) == 0 {
		return
	}
	var settings struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(m.Settings, &settings); err != nil {
		add("invalid settings: %v", err)
		return
	}
	for _, key := range slices.Sorted(maps.Keys(settings.Properties)) {
		// A boolean JSON Schema is valid and cannot name a feature.
		raw := settings.Properties[key]
		if string(raw) == "false" || string(raw) == "true" {
			continue
		}
		var property struct {
			Feature string `json:"feature"`
		}
		if err := json.Unmarshal(raw, &property); err != nil {
			add("setting %q: %v", key, err)
			continue
		}
		check("setting", key, property.Feature)
	}
}

func checkRange(errs *[]error, what, constraint string) {
	if constraint == "" {
		return
	}
	if _, err := semver.NewConstraint(constraint); err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %q is not a semver range: %w", what, constraint, err))
	}
}

type contractRequirement struct{ name, want, have string }

func (want Contracts) requirements(have Contracts) []contractRequirement {
	return []contractRequirement{
		{"protocol", want.Protocol, have.Protocol},
		{"coreApi", want.CoreAPI, have.CoreAPI},
		{"uiSdk", want.UISDK, have.UISDK},
		{"desktopApi", want.DesktopAPI, have.DesktopAPI},
	}
}

// Compatible compares each contract range with the version the core provides
// (have holds versions, not ranges) and returns one reason per range that
// fails. Empty means the plugin can run. A contract have leaves empty is not
// checked: the server offers no desktop API and the app no core API, and each
// checks only its own.
func (m *Manifest) Compatible(have Contracts) []string {
	var reasons []string
	for _, c := range m.Contracts.requirements(have) {
		if c.want == "" || c.have == "" {
			continue
		}
		constraint, err := semver.NewConstraint(c.want)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s: %q is not a semver range", c.name, c.want))
			continue
		}
		version, err := semver.NewVersion(c.have)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s: the core provides no usable version (%q)", c.name, c.have))
			continue
		}
		if !constraint.Check(version) {
			reasons = append(reasons, fmt.Sprintf("%s: plugin needs %s, core provides %s", c.name, c.want, c.have))
		}
	}
	return reasons
}

// CheckSet reports a cycle among required dependencies across manifests.
// Dependencies on plugins outside the set are ignored here.
func CheckSet(manifests []*Manifest) error {
	required := map[string][]string{}
	for _, m := range manifests {
		required[m.ID] = IDs(m.Dependencies.Required)
	}
	const (
		visiting = iota + 1
		done
	)
	state := map[string]int{}
	var path []string
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case done:
			return nil
		case visiting:
			cycle := append(path[slices.Index(path, id):], id)
			return fmt.Errorf("required dependencies form a cycle: %s", strings.Join(cycle, " -> "))
		}
		state[id] = visiting
		path = append(path, id)
		for _, dep := range required[id] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		state[id] = done
		return nil
	}
	for _, m := range manifests {
		if err := visit(m.ID); err != nil {
			return err
		}
	}
	return nil
}
