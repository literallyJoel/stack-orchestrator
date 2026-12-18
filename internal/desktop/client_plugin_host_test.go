package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// testClientPlugins are this computer's plugins under appDir, served the
// desktop API by an app that does nothing it is asked.
func testClientPlugins(appDir string) *clientPlugins {
	return newClientPlugins(appDir, func(string, any) {}, desktopapi.NewPrompts(nil), desktopActions{})
}

// helloOnThisComputer installs the hello plugin, built, in the app's own store
// under appDir, and returns this computer's plugins.
func helloOnThisComputer(t testing.TB, appDir string) *clientPlugins {
	t.Helper()
	plugins := testClientPlugins(appDir)
	plugintest.InstallBuilt(t, plugins.store, "hello", "../../plugins/hello")
	t.Cleanup(plugins.host.Stop)
	return plugins
}

func waitForHello(t testing.TB, plugins *clientPlugins) {
	t.Helper()
	waitFor("hello to run", func() bool {
		return plugins.host.States()["hello"].State == host.Running
	})
}

// noServer is an app that is not connected to a server.
type noServer struct{}

func (noServer) current(context.Context) (serverSession, error) {
	return serverSession{}, errors.New("not connected")
}
func (noServer) State() ConnectionState { return ConnectionState{} }

var _ = ginkgo.Describe("Desktop plugin host", func() {
	ginkgo.It("starts desktop parts before establishing a connection", func() {
		t := ginkgo.GinkgoTB()
		plugins := helloOnThisComputer(t, shortTempDir(t))
		connected := false
		// The connection waits for hello, so it times out if it starts first.
		plugins.start(func() {
			waitForHello(t, plugins)
			connected = true
		})
		Expect(connected).To(BeTrue(), "the connection did not start")
		waitFor("hello's greeting in its log", func() bool {
			return slices.ContainsFunc(plugins.host.Logs("hello", 100), func(l string) bool {
				return strings.Contains(l, "Hello from this computer")
			})
		})
	})

	ginkgo.It("routes local UI calls immediately after starting the desktop part", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortTempDir(t)
		plugins := helloOnThisComputer(t, appDir)
		plugins.start(func() {})
		conn := newConn(appDir)
		conn.plugins = plugins
		service := &PluginService{c: conn}

		greeting, err := service.Call("hello.GreetHere", []any{"Ada"})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(greeting.(json.RawMessage))).To(Equal(`"Hello from this computer, Ada!"`))
		// The server part's method is left to the server.
		if _, desktop, _ := plugins.call("hello.Greet", []any{"Ada"}); desktop {
			ginkgo.Fail("hello.Greet was called on this computer")
		}
	})

	ginkgo.It("serves a desktop plugin’s bundle locally", func() {
		t := ginkgo.GinkgoTB()
		appDir := t.TempDir()
		plugins := testClientPlugins(appDir)
		badge := []byte(`export default function Badge() {}`)
		plugintest.InstallFiles(t, plugins.store, map[string][]byte{
			"plugin.json": []byte(`{"id": "hello", "name": "Hello", "version": "0.1.0",
			"contracts": {"protocol": "^0.1.0", "uiSdk": "^0.1.0", "desktopApi": "^0.1.0"},
			"desktop": {"command": ["bin/hello-desktop"]},
			"ui": {"placements": [{"id": "badge", "slot": "overlay.badges", "label": "Badge", "component": "badge"}]}}`),
			"ui/chunks.json":         []byte(`{"badge.js": "` + sha256Hex(badge) + `"}`),
			"ui/" + sha256Hex(badge): badge,
		})
		chunks := newPluginChunks(appDir, noServer{}, plugins)

		if rec := get(t, chunks, "/plugins/hello/0.1.0/badge.js"); rec.Code != http.StatusOK || rec.Body.String() != string(badge) {
			ginkgo.Fail(fmt.Sprintf("with no server = %d %q", rec.Code, rec.Body))
		}
		// Another version is the server's to serve.
		Expect(get(t, chunks, "/plugins/hello/0.2.0/badge.js").Code).To(Equal(http.StatusBadGateway))
	})
})
