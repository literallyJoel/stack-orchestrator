package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/keychain"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/secret"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const manifestJSON = `{"id": "demo", "name": "Demo", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"},
	"settings": {"type": "object", "required": ["baseUrl"], "properties": {
		"baseUrl": {"type": "string", "default": "http://127.0.0.1:3773"},
		"retries": {"type": "integer", "minimum": 0},
		"token": {"type": "string", "writeOnly": true}}}}`

// newStore is the settings of a plugin "demo", over an empty keychain: with no
// secret-tool, secrets go to a private file in a folder of the test's own.
func newStore(t testing.TB) (*Store, string) {
	t.Helper()
	plugintest.PrivateKeychain(t)
	appDir := t.TempDir()
	plugins := store.Open(appDir)
	plugintest.Install(t, plugins, manifestJSON)
	return Open(appDir, plugins, Server), appDir
}

var _ = ginkgo.Describe("Plugin settings", func() {
	ginkgo.It("keeps targeted keys and defaults on the installation that owns them", func() {
		t := ginkgo.GinkgoTB()
		plugintest.PrivateKeychain(t)
		dir := t.TempDir()
		plugins := store.Open(dir)
		plugintest.Install(t, plugins, `{"id":"dual","name":"Dual","version":"1.0.0","contracts":{"protocol":"^0.1.0"},
			"settings":{"type":"object","required":["token"],"properties":{
				"token":{"type":"string","target":"server","writeOnly":true},
				"host":{"type":"string","target":"server","default":"test"},
				"editor":{"type":"string","target":"client","default":"code"},
				"shared":{"type":"boolean","default":true}}}}`)
		Expect(keychain.Save(Desktop.Keychain("dual"), "setting:token", "unrelated")).To(Succeed())
		client := Open(dir, plugins, Desktop)
		Expect(client.Get("dual")).To(Equal(map[string]any{"editor": "code", "shared": true}))
		Expect(client.Set("dual", map[string]any{"token": "wrong host"})).To(HaveOccurred())
		Expect(client.Set("dual", map[string]any{"editor": "vim"})).To(Succeed())
		Expect(keychain.Load(Desktop.Keychain("dual"), "setting:token")).To(Equal("unrelated"))

		server := Open(t.TempDir(), plugins, Server)
		Expect(server.Set("dual", nil)).To(HaveOccurred())
		Expect(server.Set("dual", map[string]any{"token": "test-secret"})).To(Succeed())
		Expect(server.Get("dual")).To(Equal(map[string]any{"host": "test", "shared": true, "token": secret.New("test-secret")}))
	})

	ginkgo.It("fill in defaults on read", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		got, err := s.Get("demo")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(1))
		Expect(got["baseUrl"]).To(Equal("http://127.0.0.1:3773"))
	})

	ginkgo.It("store secrets only in the keychain", func() {
		t := ginkgo.GinkgoTB()
		s, appDir := newStore(t)
		Expect(s.Set("demo", map[string]any{"baseUrl": "http://t3.test", "retries": 3.0, "token": "s3cret-token"})).To(Succeed())

		file, err := os.ReadFile(filepath.Join(appDir, "plugins", "settings", "demo.json"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(file)).NotTo(ContainSubstring("s3cret-token"))
		Expect(string(file)).NotTo(ContainSubstring("token"))
		Expect(string(file)).To(ContainSubstring("http://t3.test"))
		if info, _ := os.Stat(filepath.Join(appDir, "plugins", "settings", "demo.json")); info.Mode().Perm() != 0o600 {
			ginkgo.Fail(fmt.Sprintf("settings file mode = %v", info.Mode().Perm()))
		}
		Expect(keychain.Load("stack-orchestrator.plugin.demo", "setting:token")).To(Equal("s3cret-token"))

		got, err := s.Get("demo")
		Expect(err).NotTo(HaveOccurred())
		Expect(fmt.Sprint(got["token"])).To(Equal("[hidden]"))
		Expect(got["retries"]).To(BeNumerically("==", 3.0))
		Expect(Reveal(got)["token"]).To(Equal("s3cret-token"))
	})

	ginkgo.It("keep omitted secrets and clear empty ones", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		Expect(s.Set("demo", map[string]any{"token": "s3cret-token"})).To(Succeed())
		Expect(s.Set("demo", map[string]any{"retries": 1.0})).To(Succeed())
		if got, _ := s.Get("demo"); got["token"] != secret.New("s3cret-token") || got["retries"] != 1.0 {
			ginkgo.Fail(fmt.Sprintf("after leaving the token out: %v", got))
		}

		Expect(s.Set("demo", map[string]any{"token": ""})).To(Succeed())
		if got, _ := s.Get("demo"); got["token"] != nil {
			ginkgo.Fail(fmt.Sprintf("after emptying the token: %v", got))
		}
		Expect(keychain.Load("stack-orchestrator.plugin.demo", "setting:token")).Error().To(MatchError(keychain.ErrNotFound))
	})

	ginkgo.It("reject values outside the schema", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		Expect(s.Set("demo", map[string]any{"retries": 2.0})).To(Succeed())
		for name, values := range map[string]map[string]any{
			"wrong type":      {"retries": "many"},
			"out of range":    {"retries": -1.0},
			"secret not text": {"token": 12.0},
		} {
			Expect(s.Set("demo", values)).To(HaveOccurred(), "%s", name)
		}
		err := s.Set("demo", map[string]any{"retries": "many"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("/retries"))
		// The failed calls changed nothing.
		if got, _ := s.Get("demo"); got["retries"] != 2.0 {
			ginkgo.Fail(fmt.Sprintf("settings = %v", got))
		}
	})

	ginkgo.It("notify watchers until they stop", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		var seen []map[string]any
		stop := s.Watch("demo", func(v map[string]any) { seen = append(seen, v) })
		Expect(s.Set("demo", map[string]any{"token": "s3cret-token"})).To(Succeed())
		Expect(seen).To(HaveLen(1))
		Expect(Reveal(seen[0])["token"]).To(Equal("s3cret-token"))
		Expect(fmt.Sprint(seen[0]["token"])).To(Equal("[hidden]"))
		stop()
		Expect(s.Set("demo", map[string]any{})).To(Succeed())
		Expect(seen).To(HaveLen(1))
	})

	ginkgo.It("reject settings without a schema", func() {
		t := ginkgo.GinkgoTB()
		plugintest.PrivateKeychain(t)
		appDir := t.TempDir()
		plugins := store.Open(appDir)
		plugintest.Install(t, plugins, `{"id": "plain", "name": "Plain", "version": "1.0.0", "contracts": {"protocol": "^0.1.0"}}`)
		s := Open(appDir, plugins, Server)
		Expect(s.Set("plain", map[string]any{})).To(Succeed())
		Expect(s.Set("plain", map[string]any{"a": 1.0})).To(HaveOccurred(), "settings were accepted")
		Expect(s.Get("missing")).Error().To(MatchError(ContainSubstring("not installed")))
	})

	// A settings form sends back what Get gave it, hidden secrets included.
	ginkgo.It("preserve a redacted secret on save", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		Expect(s.Set("demo", map[string]any{"baseUrl": "http://t3.test", "token": "s3cret-token"})).To(Succeed())
		got, err := s.Get("demo")
		Expect(err).NotTo(HaveOccurred())
		form, err := json.Marshal(got)
		Expect(err).NotTo(HaveOccurred())
		var sent map[string]any
		Expect(json.Unmarshal(form, &sent)).To(Succeed())
		sent["baseUrl"] = "http://other.test"
		Expect(s.Set("demo", sent)).To(Succeed())
		Expect(keychain.Load("stack-orchestrator.plugin.demo", "setting:token")).To(Equal("s3cret-token"))
	})

	ginkgo.It("ignore a redacted placeholder for an unset secret", func() {
		t := ginkgo.GinkgoTB()
		s, _ := newStore(t)
		Expect(s.Set("demo", map[string]any{"token": secret.Hidden})).To(Succeed())
		values, err := s.Get("demo")
		Expect(err).NotTo(HaveOccurred())
		if _, present := values["token"]; present {
			ginkgo.Fail("a redacted field became a stored credential")
		}
	})
})
