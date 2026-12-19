package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// exampleJSON returns the example manifest from manifest.md, which must stay valid.
func exampleJSON(t testing.TB) []byte {
	t.Helper()
	md, err := os.ReadFile("../../../docs/plugins/manifest.md")
	Expect(err).NotTo(HaveOccurred())
	_, block, _ := strings.Cut(string(md), "```json\n")
	block, _, _ = strings.Cut(block, "```")
	return []byte(block)
}

// exampleDir writes the example manifest into a plugin directory.
func exampleDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	Expect(os.WriteFile(filepath.Join(dir, "plugin.json"), exampleJSON(t), 0o600)).To(Succeed())
	return dir
}

func example(t testing.TB) map[string]any {
	t.Helper()
	var doc map[string]any
	Expect(json.Unmarshal(exampleJSON(t), &doc)).To(Succeed())
	return doc
}

func parse(t testing.TB, doc map[string]any) error {
	t.Helper()
	data, err := json.Marshal(doc)
	Expect(err).NotTo(HaveOccurred())
	_, err = Parse(data)
	return err
}

func mustJSON(t testing.TB, doc map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(doc)
	Expect(err).NotTo(HaveOccurred())
	return data
}

var _ = ginkgo.Describe("Plugin manifests", func() {
	ginkgo.It("load a valid manifest", func() {
		t := ginkgo.GinkgoTB()
		m, err := Load(exampleDir(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(m.ID).To(Equal("t3"))
		Expect(m.Server.Command[0]).To(Equal("bin/t3"))
		Expect(m.Methods[1].Params[0].Name).To(Equal("repoPath"))
		Expect(m.Methods[0].ReadOnly).To(BeTrue())
		Expect(m.Methods[1].ReadOnly).To(BeFalse())
		Expect(m.MCP.Tools[0].Badge).To(Equal("reversible"))
		Expect(m.MCP.Tools[0].AskFirst).To(BeNil())
	})

	ginkgo.It("allow desktop-only plugins to omit server contracts", func() {
		m, err := Parse([]byte(`{"id": "ssh", "name": "SSH", "version": "0.1.0",
		"contracts": {"protocol": "^0.1.0", "desktopApi": "^0.1.0"},
		"desktop": {"command": ["bin/ssh-desktop"], "methods": [{"name": "ssh.Hosts"}]}}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(m.Server).To(BeNil())
		Expect(m.Desktop.Command[0]).To(Equal("bin/ssh-desktop"))
		Expect(m.Desktop.Methods[0].Name).To(Equal("ssh.Hosts"))
	})

	ginkgo.It("treat transports as desktop contributions", func() {
		m, err := Parse([]byte(`{"id": "ssh", "name": "SSH", "version": "0.1.0",
		"contracts": {"protocol": "^0.1.0", "desktopApi": "^0.1.0"},
		"desktop": {"command": ["bin/ssh-desktop"]},
		"contributes": [{"point": "core.transport", "version": "^0.1.0"}],
		"transport": {"encryption": "SSH", "authentication": "SSH keys"}}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(m.Server).To(BeNil())
		Expect(m.Transport.Encryption).To(Equal("SSH"))
		Expect(m.Transport.Authentication).To(Equal("SSH keys"))
	})

	ginkgo.It("report missing files", func() {
		t := ginkgo.GinkgoTB()
		if _, err := Load(t.TempDir()); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("err = %v, want not-exist", err))
		}
	})

	ginkgo.It("include the file path in load errors", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{}`), 0o600)).To(Succeed())
		_, err := Load(dir)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(filepath.Join(dir, "plugin.json")))
	})

	ginkgo.Context("reject invalid declarations", func() {
		set := func(path string, value any) func(map[string]any) {
			return func(doc map[string]any) { doc[path] = value }
		}
		tests := []struct {
			name   string
			mutate func(map[string]any)
			want   string
		}{
			// The schema's job, spot-checked: the library is wired up and reports the property.
			{"core namespace as id", set("id", "secrets"), "id"},
			{"unknown field", set("surprise", true), "surprise"},
			{"desktop part without a command", set("desktop", map[string]any{}), "command"},
			{"server part without coreApi", set("contracts", map[string]any{"protocol": "^0.1.0", "uiSdk": "^0.1.0"}), "coreApi"},
			{"desktop part without desktopApi", set("desktop", map[string]any{"command": []any{"bin/d"}}), "desktopApi"},
			{"readOnly that is not a boolean", func(d map[string]any) {
				d["methods"] = []any{map[string]any{"name": "t3.Status", "readOnly": "yes"}}
			}, "readOnly"},
			// The rules the schema cannot express.
			{"method without the id prefix", func(d map[string]any) {
				d["methods"] = []any{map[string]any{"name": "other.Status"}}
			}, `method "other.Status" must start with the plugin id "t3"`},
			{"duplicate method", func(d map[string]any) {
				d["methods"] = []any{map[string]any{"name": "t3.Status"}, map[string]any{"name": "t3.Status"}}
			}, `method "t3.Status" is listed twice`},
			{"method in both parts", func(d map[string]any) {
				d["contracts"].(map[string]any)["desktopApi"] = "^0.1.0"
				d["desktop"] = map[string]any{"command": []any{"bin/d"}, "methods": []any{map[string]any{"name": "t3.Status"}}}
			}, `method "t3.Status" is listed twice`},
			{"tool without the id prefix", func(d map[string]any) {
				d["mcp"] = map[string]any{"tools": []any{map[string]any{
					"name": "x.tool", "description": "d", "input": map[string]any{"type": "object"}, "badge": "read",
				}}}
			}, `tool "x.tool" must start with the plugin id`},
			{"annotation key without the id prefix", func(d map[string]any) {
				d["annotations"] = map[string]any{"x.thread": map[string]any{"type": "object"}}
			}, `annotation key "x.thread" must start with`},
			{"extension point without the id prefix", func(d map[string]any) {
				d["extensionPoints"] = []any{map[string]any{"name": "x.point", "kind": "additive", "version": "0.1.0"}}
			}, `extension point "x.point" must start with`},
			{"contribution to an unlisted owner", func(d map[string]any) {
				d["contributes"] = []any{map[string]any{"point": "git.hook", "version": "^1.0.0"}}
			}, `"git.hook", whose owner is not in dependencies`},
			{"contract range that is not semver", func(d map[string]any) {
				d["contracts"] = map[string]any{"protocol": "not a range", "coreApi": "^0.1.0", "uiSdk": "^0.1.0"}
			}, "contracts.protocol"},
			{"duplicate placement id", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "a", "slot": "page", "label": "A", "component": "A"},
					map[string]any{"id": "a", "slot": "page", "label": "B", "component": "B"},
				}}
			}, `placement id "a" is used twice`},
			{"slot owned by an unlisted plugin", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "a", "slot": "git.panel", "label": "A", "component": "A"},
				}}
			}, `slot "git.panel", whose owner is not in dependencies`},
			{"nav item opening no page", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "n", "slot": "nav.item", "label": "N", "page": "missing"},
				}}
			}, `opens page "missing"`},
			{"nav item with an icon that is not offered", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "pg", "slot": "page", "label": "P", "component": "P"},
					map[string]any{"id": "n", "slot": "nav.item", "label": "N", "page": "pg", "icon": "not-an-icon"},
				}}
			}, "/ui/placements/1/icon"},
			{"nav item with an accent outside the palette", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "pg", "slot": "page", "label": "P", "component": "P"},
					map[string]any{"id": "n", "slot": "nav.item", "label": "N", "page": "pg", "accent": "chartreuse"},
				}}
			}, "/ui/placements/1/accent"},
			{"icon on a slot that draws none", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "p", "slot": "page", "label": "P", "component": "P", "icon": "rocket"},
				}}
			}, "/ui/placements/0"},
			{"accent on a slot that draws none", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "p", "slot": "page", "label": "P", "component": "P", "accent": "teal"},
				}}
			}, "/ui/placements/0"},
			{"columns outside dashboard.card", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "p", "slot": "page", "label": "P", "component": "P", "columns": 2},
				}}
			}, "/ui/placements/0"},
			{"method on a slot that does not use one", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "p", "slot": "page", "label": "P", "component": "P", "method": "t3.Status"},
				}}
			}, "/ui/placements/0"},
			{"overlay source needing a method the plugin lacks", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "s", "slot": "overlay.source", "label": "S", "component": "S", "method": "t3.Missing"},
				}}
			}, `needs method "t3.Missing", which the plugin does not list`},
			{"gates without contributing core.gate", func(d map[string]any) {
				d["gates"] = []any{map[string]any{"point": "stack.beforeUp"}}
			}, "contributes"},
			{"strategy without contributing core.swapStrategy", func(d map[string]any) {
				d["contributes"] = []any{map[string]any{"point": "core.gate", "version": "^0.1.0"}}
				d["strategy"] = map[string]any{"name": "Blue-green", "requires": map[string]any{"healthcheck": true}}
			}, "contributes"},
			{"transport without contributing core.transport", func(d map[string]any) {
				d["transport"] = map[string]any{"encryption": "SSH"}
			}, "contributes"},
			{"core.transport without a desktop part", func(d map[string]any) {
				d["contributes"] = []any{map[string]any{"point": "core.transport", "version": "^0.1.0"}}
			}, "desktop"},
			{"two gates at one point", func(d map[string]any) {
				d["contributes"] = []any{map[string]any{"point": "core.gate", "version": "^0.1.0"}}
				d["gates"] = []any{map[string]any{"point": "stack.beforeUp"}, map[string]any{"point": "stack.beforeUp", "after": []any{"x"}}}
			}, `two gates at "stack.beforeUp"`},
			{"section in an unknown category", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "s", "slot": "settings.section", "label": "S", "component": "S", "category": "nowhere"},
				}}
			}, `category "nowhere"`},
			{"own category named like the plugin's card", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "plugin", "slot": "settings.category", "label": "Mine"},
				}}
			}, `settings.category "plugin"`},
			{"dependency range that is not semver", func(d map[string]any) {
				d["dependencies"] = map[string]any{"optional": []any{map[string]any{"id": "mcp", "version": "soon"}}}
			}, "dependency mcp"},
			{"feature needing a plugin outside dependencies", func(d map[string]any) {
				d["features"] = []any{map[string]any{"id": "agentAssist", "label": "A", "plugins": []any{"agents"}}}
			}, `feature "agentAssist" needs "agents", which is not in dependencies`},
			{"feature declared twice", func(d map[string]any) {
				f := map[string]any{"id": "handoffs", "label": "H", "plugins": []any{"handoff"}}
				d["features"] = []any{f, f}
			}, `feature "handoffs" is declared twice`},
			{"tool naming an undeclared feature", func(d map[string]any) {
				d["mcp"].(map[string]any)["tools"].([]any)[0].(map[string]any)["feature"] = "missing"
			}, `tool "t3.link_thread" names feature "missing"`},
			{"placement naming an undeclared feature", func(d map[string]any) {
				d["ui"].(map[string]any)["placements"].([]any)[0].(map[string]any)["feature"] = "missing"
			}, `placement "connection" names feature "missing"`},
			{"setting naming an undeclared feature", func(d map[string]any) {
				d["settings"].(map[string]any)["properties"].(map[string]any)["alwaysValid"] = true
				d["settings"].(map[string]any)["properties"].(map[string]any)["baseUrl"].(map[string]any)["feature"] = "missing"
			}, `setting "baseUrl" names feature "missing"`},
			{"own category named like an app category", func(d map[string]any) {
				d["ui"] = map[string]any{"placements": []any{
					map[string]any{"id": "agents", "slot": "settings.category", "label": "Mine"},
				}}
			}, `settings.category "agents"`},
		}
		for _, tt := range tests {
			ginkgo.It(tt.name, func() {
				t := ginkgo.GinkgoTB()
				doc := example(t)
				tt.mutate(doc)
				err := parse(t, doc)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(tt.want))
			})
		}
	})

	ginkgo.It("read dependency ranges and feature declarations", func() {
		t := ginkgo.GinkgoTB()
		m, err := Load(exampleDir(t))
		Expect(err).NotTo(HaveOccurred())
		if got := m.Dependencies.Optional; len(got) != 2 || got[0] != (Dependency{ID: "handoff"}) || got[1] != (Dependency{ID: "mcp", Version: "^0.1.0"}) {
			ginkgo.Fail(fmt.Sprintf("optional dependencies = %+v, want a plain ID and one with a range", got))
		}
		Expect(m.Features).To(HaveLen(2))
		Expect(m.Features[1].ID).To(Equal("agentLink"))
		Expect(m.Features[1].Plugins[0].ID).To(Equal("mcp"))
		Expect(m.MCP.Tools[0].Feature).To(Equal("agentLink"))
	})

	ginkgo.It("accept plugin and core UI slots and categories", func() {
		t := ginkgo.GinkgoTB()
		doc := example(t)
		doc["ui"] = map[string]any{"placements": []any{
			map[string]any{"id": "cat", "slot": "settings.category", "label": "Mine"},
			map[string]any{"id": "sec", "slot": "settings.section", "label": "S", "component": "S", "category": "cat"},
			map[string]any{"id": "panel", "slot": "settings.section", "label": "P", "component": "P", "category": "plugin"},
			map[string]any{"id": "pg", "slot": "page", "label": "P", "component": "P"},
			map[string]any{"id": "nav", "slot": "nav.item", "label": "N", "page": "pg", "when": "showNav"},
			map[string]any{"id": "card", "slot": "dashboard.card", "label": "C", "component": "C", "columns": 2},
			map[string]any{"id": "panel-action", "slot": "repos.actions", "label": "A", "component": "A", "display": "menu"},
			map[string]any{"id": "repo-badge", "slot": "repo.badges", "label": "B", "component": "B"},
			map[string]any{"id": "source", "slot": "overlay.source", "label": "From a branch set", "component": "S"},
			map[string]any{"id": "own", "slot": "t3.panel", "label": "O", "component": "O"},
			map[string]any{"id": "dep", "slot": "handoff.panel", "label": "H", "component": "H"},
		}}
		Expect(parse(t, doc)).To(Succeed())
	})

	ginkgo.It("read icons and accents for navigation and settings", func() {
		t := ginkgo.GinkgoTB()
		doc := example(t)
		doc["ui"] = map[string]any{"placements": []any{
			map[string]any{"id": "pg", "slot": "page", "label": "P", "component": "P"},
			map[string]any{"id": "nav", "slot": "nav.item", "label": "N", "page": "pg", "icon": "rocket", "accent": "teal"},
			map[string]any{"id": "cat", "slot": "settings.category", "label": "Mine", "icon": "git-branch", "accent": "orange"},
		}}
		m, err := Parse(mustJSON(t, doc))
		Expect(err).NotTo(HaveOccurred())
		if got := m.UI.Placements[1]; got.Icon != "rocket" || got.Accent != "teal" {
			ginkgo.Fail(fmt.Sprintf("nav item icon, accent = %q, %q; want rocket, teal", got.Icon, got.Accent))
		}
		if got := m.UI.Placements[2]; got.Icon != "git-branch" || got.Accent != "orange" {
			ginkgo.Fail(fmt.Sprintf("category icon, accent = %q, %q; want git-branch, orange", got.Icon, got.Accent))
		}
	})

	ginkgo.It("read gates registered on core extension points", func() {
		t := ginkgo.GinkgoTB()
		doc := example(t)
		// The core owns core.gate, so it needs no dependency.
		doc["contributes"] = []any{map[string]any{"point": "core.gate", "version": "^0.1.0"}}
		doc["gates"] = []any{map[string]any{"point": "swap.beforeSwitch", "timeout": 60, "before": []any{"deploy-checks"}}}
		data, err := json.Marshal(doc)
		Expect(err).NotTo(HaveOccurred())
		m, err := Parse(data)
		Expect(err).NotTo(HaveOccurred())
		if g := m.Gates[0]; g.Point != "swap.beforeSwitch" || g.Timeout != 60 || g.Before[0] != "deploy-checks" {
			ginkgo.Fail(fmt.Sprintf("gate = %+v", g))
		}
	})

	ginkgo.It("check the contracts offered by each host", func() {
		t := ginkgo.GinkgoTB()
		m, err := Load(exampleDir(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(m.Compatible(Contracts{Protocol: "0.1.4", CoreAPI: "0.1.0", UISDK: "0.1.0"})).To(BeEmpty())
		got := m.Compatible(Contracts{Protocol: "0.2.0", CoreAPI: "0.1.0", UISDK: "0.0.9"})
		Expect(got).To(HaveLen(2))
		for contract, version := range map[string]string{"protocol": "0.2.0", "uiSdk": "0.0.9"} {
			if !slices.ContainsFunc(got, func(reason string) bool {
				return strings.Contains(reason, contract) && strings.Contains(reason, "^0.1.0") && strings.Contains(reason, version)
			}) {
				ginkgo.Fail(fmt.Sprintf("missing %s incompatibility for %s in %q", contract, version, got))
			}
		}
		// The app offers no core API, so it leaves coreApi to the server.
		Expect(m.Compatible(Contracts{Protocol: "0.1.4", UISDK: "0.1.0", DesktopAPI: "0.1.0"})).To(BeEmpty())
	})

	ginkgo.Context("dependency graph validation", func() {
		m := func(id string, required ...string) *Manifest {
			deps := make([]Dependency, len(required))
			for i, r := range required {
				deps[i] = Dependency{ID: r}
			}
			return &Manifest{ID: id, Dependencies: Dependencies{Required: deps}}
		}
		ginkgo.It("chain and missing dependency", func() {
			Expect(CheckSet([]*Manifest{m("a", "b"), m("b", "c"), m("c", "absent")})).To(Succeed())
		})
		ginkgo.It("optional dependencies may loop", func() {
			a := m("a")
			a.Dependencies.Optional = []Dependency{{ID: "b"}}
			b := m("b", "a")
			Expect(CheckSet([]*Manifest{a, b})).To(Succeed())
		})
		ginkgo.It("cycle across three manifests", func() {
			err := CheckSet([]*Manifest{m("a", "b"), m("b", "c"), m("c", "a")})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("a -> b -> c -> a"))
		})

	})
})
