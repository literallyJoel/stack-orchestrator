package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// releasePlugin runs build/plugin-release.sh on a small plugin with a server
// part, a desktop part and a UI for this machine's platform, and returns the
// output directory. The tag says 0.2.0 while the manifest still says 0.1.0, as
// when a release is cut from commits alone.
func releasePlugin(t testing.TB) (outDir, chunksSHA string) {
	t.Helper()
	for _, tool := range []string{"bash", "jq", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	script, err := filepath.Abs("../../build/plugin-release.sh")
	Expect(err).NotTo(HaveOccurred())
	repo := t.TempDir()
	files := map[string]string{
		"go.mod":                            "module example.test/plugins\n\ngo 1.21\n",
		"plugins/hello/main.go":             "package main\n\nfunc main() {}\n",
		"plugins/hello/desktop/main.go":     "package main\n\nfunc main() {}\n",
		"plugins/hello/ui/dist/chunks.json": `{"badge":"abc"}`,
		"plugins/hello/plugin.json": `{"id":"hello","name":"Hello","version":"0.1.0","description":"Says hello.",
			"contracts":{"protocol":"^0.1.0","coreApi":"^0.1.0","desktopApi":"^0.1.0"},"server":{"command":["bin/hello"]},
			"desktop":{"command":["bin/hello-desktop"]}}`,
	}
	for name, content := range files {
		path := filepath.Join(repo, name)
		Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
		Expect(os.WriteFile(path, []byte(content), 0o644)).To(Succeed())
	}
	outDir = filepath.Join(t.TempDir(), "out")
	cmd := exec.Command("bash", script, "plugin-hello/v0.2.0", outDir)
	cmd.Dir = repo
	// The synthetic module has no repository of its own, even when TMPDIR is in a checkout.
	cmd.Env = append(os.Environ(), "GOFLAGS=-buildvcs=false", "GITHUB_REPOSITORY=owner/repo", "PLUGIN_TARGETS="+runtime.GOOS+"/"+runtime.GOARCH)
	if out, err := cmd.CombinedOutput(); err != nil {
		ginkgo.Fail(fmt.Sprintf("release script: %v\n%s", err, out))
	}
	sum := sha256.Sum256([]byte(files["plugins/hello/ui/dist/chunks.json"]))
	return outDir, hex.EncodeToString(sum[:])
}

// serveRelease serves a release's files and rewrites the catalogue's archive
// URLs, which point at GitHub, to the test server.
func serveRelease(t testing.TB, outDir string) *PluginService {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(outDir, "catalogue.json"))
	Expect(err).NotTo(HaveOccurred())
	var c catalogue.Catalogue
	Expect(json.Unmarshal(data, &c)).To(Succeed())
	srv := httptest.NewServer(http.FileServer(http.Dir(outDir)))
	t.Cleanup(srv.Close)
	for _, versions := range c.Plugins {
		for _, v := range versions {
			for platform, a := range v.Archives {
				a.URL = srv.URL + "/" + filepath.Base(a.URL)
				v.Archives[platform] = a
			}
		}
	}
	if data, err = json.Marshal(c); err != nil {
		ginkgo.Fail(fmt.Sprint(err))
	}
	Expect(os.WriteFile(filepath.Join(outDir, "catalogue.json"), data, 0o644)).To(Succeed())
	s := newPluginService(t)
	s.catalogueURL = srv.URL + "/catalogue.json"
	return s
}

// uiPlugin is the manifest of a plugin that has a UI and no server part, so
// enabling it starts no process.
func uiPlugin(id, version, coreAPI string) string {
	return fmt.Sprintf(`{"id": %q, "name": "Plugin %s", "version": %q, "description": "A test plugin.",
		"contracts": {"protocol": "^0.1.0", "coreApi": %q, "uiSdk": "^0.1.0"},
		"ui": {"placements": [{"id": "badge", "slot": "overlay.badges", "component": "badge", "label": "Badge"}]}}`,
		id, id, version, coreAPI)
}

// writePluginArchive writes a plugin archive holding manifest as plugin.json
// and files, and returns its path.
func writePluginArchive(t testing.TB, manifest string, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files = maps.Clone(files)
	if files == nil {
		files = map[string][]byte{}
	}
	files["plugin.json"] = []byte(manifest)
	for name, data := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		Expect(err).NotTo(HaveOccurred())
		Expect(w.Write(data)).Error().NotTo(HaveOccurred())
	}
	Expect(zw.Close()).To(Succeed())
	path := filepath.Join(t.TempDir(), "plugin.zip")
	Expect(os.WriteFile(path, buf.Bytes(), 0o600)).To(Succeed())
	return path
}

// newPluginService is a service over an empty app folder.
func newPluginService(t testing.TB) *PluginService {
	t.Helper()
	// Not t.TempDir: a plugin's socket path must be short.
	return newPluginServiceIn(t, shortDir(t))
}

func newPluginServiceIn(t testing.TB, appDir string) *PluginService {
	t.Helper()
	st := store.Open(appDir)
	ps := settings.Open(appDir, st, settings.Server)
	emit := func(string, any) {}
	d := &Deps{AppDir: appDir, Jobs: jobs.NewManager(emit)}
	sup := host.New(appDir, host.ServerPart, st, ps, d.pick, emit)
	api := coreapi.New(d.Jobs, ps, d.root, d.OpenURL, emit)
	api.Register(sup.API())
	coreapi.NewEvents(api).Register(sup.API())
	t.Cleanup(sup.Stop)
	return &PluginService{d: d, store: st, host: sup, settings: ps}
}

func (s *PluginService) installUI(t testing.TB, id, version string, files map[string][]byte) {
	t.Helper()
	Expect(s.InstallFile(writePluginArchive(t, uiPlugin(id, version, "^0.1.0"), files))).To(Succeed())
}

func pluginList(t testing.TB, s *PluginService) []PluginInfo {
	t.Helper()
	list, err := s.List()
	Expect(err).NotTo(HaveOccurred())
	return list
}

// fakePluginArchive builds the host package's fake plugin into an archive
// whose plugin reports version.
func fakePluginArchive(t testing.TB, version string) string {
	t.Helper()
	exe := plugintest.Build(t, "../plugin/host/testdata/fakeplugin")
	manifest := fmt.Sprintf(`{"id": "fake", "name": "Fake", "version": %q,
		"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"}, "server": {"command": ["bin/fake", "ok", %[1]q]}}`, version)
	return writePluginArchive(t, manifest, map[string][]byte{"bin/fake": exe})
}

// providerPlugin is the manifest of a plugin that contributes handoff.provider.
// It is never started, so its server part needs no program.
func providerPlugin(id string) string {
	return fmt.Sprintf(`{"id": %q, "name": "Plugin %s", "version": "1.0.0",
		"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"}, "server": {"command": ["bin/%s"]},
		"dependencies": {"required": ["handoff"]},
		"contributes": [{"point": "handoff.provider", "version": "^0.1.0"}]}`, id, id, id)
}

// installBuiltPlugin installs plugins/<id> as it would be released (its own
// plugin.json and a binary built from it), enables it and waits until it runs.
func installBuiltPlugin(t testing.TB, id string) *PluginService {
	t.Helper()
	return installBuiltPluginOn(t, newPluginService(t), id)
}

// installBuiltPluginOn is installBuiltPlugin on a service the test made.
func installBuiltPluginOn(t testing.TB, s *PluginService, id string) *PluginService {
	t.Helper()
	return installPluginFrom(t, s, "../../plugins/"+id)
}

// installPluginFrom builds the plugin whose source and plugin.json are in dir,
// installs and enables it on s, and waits until it runs.
func installPluginFrom(t testing.TB, s *PluginService, dir string) *PluginService {
	t.Helper()
	exe := plugintest.Build(t, dir)
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	Expect(err).NotTo(HaveOccurred())
	return startPlugin(t, s, manifest, exe)
}

func startPlugin(t testing.TB, s *PluginService, data, exe []byte) *PluginService {
	t.Helper()
	m, err := manifest.Parse(data)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.InstallFile(writePluginArchive(t, string(data), map[string][]byte{m.Server.Command[0]: exe}))).To(Succeed())
	Expect(s.Enable(m.ID)).To(Succeed())
	waitForState(s, m.ID, host.Running)
	return s
}

// waitForState waits until the plugin is in state.
func waitForState(s *PluginService, id string, state host.State) {
	ginkgo.GinkgoHelper()
	Eventually(func() host.State { return s.host.States()[id].State }, 10*time.Second, 10*time.Millisecond).Should(Equal(state), "plugin %s", id)
}

var _ = ginkgo.Describe("Plugin service", func() {
	ginkgo.It("lists and installs available releases", func() {
		t := ginkgo.GinkgoTB()
		outDir, chunksSHA := releasePlugin(t)
		s := serveRelease(t, outDir)

		c, err := s.Available(context.Background())
		Expect(err).NotTo(HaveOccurred())
		versions := c.Plugins["hello"]
		Expect(versions).To(HaveLen(1))
		if v := versions[0]; v.Version != "0.2.0" || v.Contracts.CoreAPI != "^0.1.0" || v.Chunks != chunksSHA || !v.Desktop {
			ginkgo.Fail(fmt.Sprintf("catalogue entry is %+v", v))
		}

		Expect(s.Install(context.Background(), "hello", "0.2.0")).To(Succeed())
		st, err := s.store.State()
		Expect(err).NotTo(HaveOccurred())
		Expect(st["hello"].Version).To(Equal("0.2.0"))
		// The one archive holds both parts' programs.
		exe := map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]
		for _, program := range []string{"bin/hello", "bin/hello-desktop"} {
			if _, err := s.store.ReadCurrentFile("hello", program+exe); err != nil {
				ginkgo.Fail(fmt.Sprintf("%s: %v", program, err))
			}
		}
	})

	ginkgo.It("refuses a modified archive", func() {
		t := ginkgo.GinkgoTB()
		outDir, _ := releasePlugin(t)
		s := serveRelease(t, outDir)
		archives, err := filepath.Glob(filepath.Join(outDir, "*.zip"))
		Expect(err).NotTo(HaveOccurred())
		Expect(archives).To(HaveLen(1))
		Expect(os.WriteFile(archives[0], []byte("not the release"), 0o644)).To(Succeed())

		Expect(s.Install(context.Background(), "hello", "0.2.0")).To(HaveOccurred(), "installed an archive that does not match the catalogue's checksum")
		if st, _ := s.store.State(); len(st) != 0 {
			ginkgo.Fail(fmt.Sprintf("state is %+v", st))
		}
	})

	ginkgo.It("reports an unknown version", func() {
		t := ginkgo.GinkgoTB()
		outDir, _ := releasePlugin(t)
		s := serveRelease(t, outDir)
		Expect(s.Install(context.Background(), "hello", "9.9.9")).To(HaveOccurred(), "installed a version the catalogue does not list")
	})

	ginkgo.It("describes installed plugins", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", nil)
		// The service refuses an incompatible plugin, so this one is in the store
		// as one is after the core changes.
		if _, _, err := s.store.InstallFile(writePluginArchive(t, uiPlugin("future", "1.0.0", "^9.0.0"), nil), nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}

		list := pluginList(t, s)
		Expect(list).To(HaveLen(2))
		Expect(list[0].ID).To(Equal("future"))
		Expect(list[1].ID).To(Equal("hello"))
		hello := list[1]
		Expect(hello.Name).To(Equal("Plugin hello"))
		Expect(hello.Version).To(Equal("1.0.0"))
		Expect(hello.Enabled).To(BeFalse())
		Expect(hello.State).To(Equal(host.Stopped))
		Expect(hello.Incompatible).To(BeEmpty())
		Expect(hello.CanRollback).To(BeFalse())
		Expect(hello.Placements).To(HaveLen(1))
		Expect(hello.Placements[0].Slot).To(Equal("overlay.badges"))
		Expect(list[0].Incompatible).NotTo(BeEmpty())
		// The Plugins page reads the lists' lengths, so none may be null.
		if data, _ := json.Marshal(hello); !strings.Contains(string(data), `"dependencies":{"required":[],"optional":[]}`) {
			ginkgo.Fail(fmt.Sprintf("hello as JSON = %s", data))
		}
	})

	ginkgo.It("lists tools, dependencies and settings schema", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		m := `{"id": "hello", "name": "Hello", "version": "1.0.0",
		"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0", "uiSdk": "^0.1.0"},
		"server": {"command": ["./hello"]},
		"dependencies": {"required": ["base"], "optional": ["extra"]},
		"settings": {"type": "object", "properties": {"token": {"type": "string", "writeOnly": true}}},
		"mcp": {"tools": [
			{"name": "hello.look", "description": "Looks.", "badge": "read", "input": {"type": "object"}},
			{"name": "hello.stop", "description": "Stops.", "badge": "interrupting", "input": {"type": "object"}},
			{"name": "hello.nudge", "description": "Nudges.", "badge": "reversible", "askFirst": true, "input": {"type": "object"}}]}}`
		if _, _, err := s.store.InstallFile(writePluginArchive(t, m, nil), nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		info := pluginList(t, s)[0]
		asks := map[string]bool{}
		for _, tool := range info.Tools {
			asks[tool.Name] = tool.AskFirst
		}
		Expect(asks).To(HaveLen(3))
		Expect(asks["hello.look"]).To(BeFalse())
		Expect(asks["hello.stop"]).To(BeTrue())
		Expect(asks["hello.nudge"]).To(BeTrue())
		Expect(slices.Equal(info.Dependencies.Required, []string{"base"})).To(BeTrue())
		Expect(slices.Equal(info.Dependencies.Optional, []string{"extra"})).To(BeTrue())
		Expect(string(info.Settings)).To(ContainSubstring("writeOnly"))
	})

	ginkgo.It("keeps enabled state in sync", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", nil)

		Expect(s.Enable("hello")).To(Succeed())
		if list := pluginList(t, s); !list[0].Enabled {
			ginkgo.Fail(fmt.Sprintf("after Enable: %+v", list[0]))
		}
		Expect(s.Disable("hello")).To(Succeed())
		if list := pluginList(t, s); list[0].Enabled {
			ginkgo.Fail(fmt.Sprintf("after Disable: %+v", list[0]))
		}
		Expect(s.Enable("nope")).To(HaveOccurred(), "enabled a plugin that is not installed")
	})

	ginkgo.It("restores the previous version on rollback", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", nil)
		Expect(s.Rollback("hello")).To(HaveOccurred(), "rolled back a plugin with one version")
		s.installUI(t, "hello", "1.1.0", nil)
		if list := pluginList(t, s); list[0].Version != "1.1.0" || !list[0].CanRollback {
			ginkgo.Fail(fmt.Sprintf("after the update: %+v", list[0]))
		}

		Expect(s.Rollback("hello")).To(Succeed())
		if list := pluginList(t, s); list[0].Version != "1.0.0" {
			ginkgo.Fail(fmt.Sprintf("after Rollback: %+v", list[0]))
		}
	})

	ginkgo.It("removes a plugin and its files", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortDir(t)
		s := newPluginServiceIn(t, appDir)
		s.installUI(t, "hello", "1.0.0", map[string][]byte{"ui/badge.js": []byte("export {}")})
		s.installUI(t, "other", "1.0.0", nil)
		Expect(s.Enable("hello")).To(Succeed())

		Expect(s.Remove("hello")).To(Succeed())
		if list := pluginList(t, s); len(list) != 1 || list[0].ID != "other" {
			ginkgo.Fail(fmt.Sprintf("list after Remove = %+v", list))
		}
		Expect(s.Bundle("hello")).Error().To(HaveOccurred(), "a removed plugin still has a bundle")
		// Only the blobs the other plugin lists are left: its manifest.
		blobs, err := filepath.Glob(filepath.Join(appDir, "plugins", "blobs", "sha256", "*"))
		Expect(err).NotTo(HaveOccurred())
		Expect(blobs).To(HaveLen(1))
		Expect(s.Remove("hello")).To(HaveOccurred(), "removed a plugin twice")
	})

	ginkgo.It("lists chunks for the active version", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", map[string][]byte{"ui/chunks.json": []byte(`{"badge": "abc"}`), "ui/abc": []byte("v1")})
		s.installUI(t, "hello", "1.1.0", map[string][]byte{"ui/chunks.json": []byte(`{"badge": "def"}`), "ui/def": []byte("v2")})
		s.installUI(t, "plain", "1.0.0", nil)

		if got, err := s.Bundle("hello"); err != nil || !maps.Equal(got, map[string]string{"badge": "def"}) {
			ginkgo.Fail(fmt.Sprintf("Bundle(hello) = %v, %v", got, err))
		}
		if got, err := s.Chunk("hello", "def"); err != nil || string(got) != "v2" {
			ginkgo.Fail(fmt.Sprintf("Chunk(hello, def) = %q, %v", got, err))
		}
		Expect(s.Chunk("hello", "abc")).Error().To(HaveOccurred(), "Chunk served a chunk of the previous version")
		if got, err := s.Bundle("plain"); err != nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("Bundle(plain) = %v, %v", got, err))
		}
		Expect(s.Bundle("nope")).Error().To(HaveOccurred(), "Bundle of a plugin that is not installed succeeded")
	})

	// This spec runs the host package's fake plugin through the service.
	ginkgo.It("runs a plugin and collects logs", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		Expect(s.InstallFile(fakePluginArchive(t, "1.0.0"))).To(Succeed())
		Expect(s.Enable("fake")).To(Succeed())
		waitForState(s, "fake", host.Running)
		Eventually(func() []string { return s.Logs("fake", 100) }, 5*time.Second).
			Should(ContainElement(ContainSubstring("socket mode")))
		Expect(s.Disable("fake")).To(Succeed())
		waitForState(s, "fake", host.Stopped)
	})

	ginkgo.It("restarts an enabled plugin after an upgrade", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		Expect(s.InstallFile(fakePluginArchive(t, "1.0.0"))).To(Succeed())
		Expect(s.Enable("fake")).To(Succeed())
		waitForState(s, "fake", host.Running)
		Expect(s.host.RunningManifests()).To(ConsistOf(HaveField("Version", "1.0.0")))

		Expect(s.InstallFile(fakePluginArchive(t, "1.1.0"))).To(Succeed())
		waitForState(s, "fake", host.Running)
		Expect(s.host.RunningManifests()).To(ConsistOf(HaveField("Version", "1.1.0")))
	})

	ginkgo.It("refuses incompatible server versions", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", nil)
		err := s.InstallFile(writePluginArchive(t, uiPlugin("hello", "2.0.0", "^9.0.0"), nil))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("hello 2.0.0 cannot run here"))
		if list := pluginList(t, s); list[0].Version != "1.0.0" || list[0].CanRollback {
			ginkgo.Fail(fmt.Sprintf("after the refused install: %+v", list[0]))
		}
	})

	ginkgo.It("redacts secrets in returned settings", func() {
		t := ginkgo.GinkgoTB()
		plugintest.PrivateKeychain(t)
		s := newPluginService(t)
		manifest := `{"id": "demo", "name": "Demo", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"},
		"settings": {"type": "object", "properties": {
			"baseUrl": {"type": "string", "default": "http://127.0.0.1:3773"},
			"token": {"type": "string", "writeOnly": true}}}}`
		Expect(s.InstallFile(writePluginArchive(t, manifest, nil))).To(Succeed())

		Expect(s.SetSettings("demo", map[string]any{"token": "s3cret-token"})).To(Succeed())
		got, err := s.Settings("demo")
		Expect(err).NotTo(HaveOccurred())
		data, err := json.Marshal(got)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal(`{"baseUrl":"http://127.0.0.1:3773","token":"[hidden]"}`))
		Expect(s.SetSettings("demo", map[string]any{"baseUrl": 5})).To(HaveOccurred(), "accepted a number for a string setting")
	})

	ginkgo.It("lists only enabled dependents", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		if _, _, err := s.store.InstallFile(writePluginArchive(t, providerPlugin("t3"), nil), nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		if got, err := s.Dependents("handoff"); err != nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("with t3 disabled: %+v, %v", got, err))
		}
		Expect(s.store.SetEnabled("t3", true)).To(Succeed())
		got, err := s.Dependents("handoff")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got[0].Plugin).To(Equal("t3"))
		Expect(got[0].Required).To(BeTrue())
		Expect(slices.Equal(got[0].Contributions, []string{"handoff.provider"})).To(BeTrue())
	})

	ginkgo.It("persists the selection in workspace settings", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		if _, _, err := s.store.InstallFile(writePluginArchive(t, providerPlugin("t3"), nil), nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		Expect(config.WriteWorkspace(s.d.AppDir, t.TempDir())).To(Succeed())

		Expect(s.Pick("handoff.other", "t3")).To(HaveOccurred(), "picked a plugin for a point it does not contribute to")
		Expect(s.Pick("handoff.provider", "t3")).To(Succeed())
		Expect(s.d.pick("handoff.provider")).To(Equal("t3"))
		Expect(s.Pick("handoff.provider", "")).To(Succeed())
		Expect(s.d.pick("handoff.provider")).To(Equal(""))
	})

	ginkgo.It("skips settings reads for unconditional placements", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		s.installUI(t, "hello", "1.0.0", nil)
		s.settings = nil // Listing a static badge must not need the settings store.
		if got := pluginList(t, s); len(got) != 1 || len(got[0].Placements) != 1 {
			ginkgo.Fail(fmt.Sprintf("plugins = %+v", got))
		}
	})

	ginkgo.It("shows conditional placements only while enabled", func() {
		t := ginkgo.GinkgoTB()
		s := newPluginService(t)
		m := `{"id": "demo", "name": "Demo", "version": "1.0.0", "contracts": {"protocol": "^0.1.0", "uiSdk": "^0.1.0"},
		"settings": {"type": "object", "properties": {"showNav": {"type": "boolean", "default": false}}},
		"ui": {"placements": [
			{"id": "home", "slot": "page", "component": "home", "label": "Home"},
			{"id": "nav", "slot": "nav.item", "label": "Home", "page": "home", "when": "showNav"}]}}`
		Expect(s.InstallFile(writePluginArchive(t, m, nil))).To(Succeed())
		Expect(len(pluginList(t, s)[0].Placements)).To(BeNumerically("==", 1))
		Expect(s.SetSettings("demo", map[string]any{"showNav": true})).To(Succeed())
		Expect(len(pluginList(t, s)[0].Placements)).To(BeNumerically("==", 2))
	})
})
