package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

// mcpRequest and mcpReply are what the connected server's mcp.Relay takes and
// returns, as the relay sends them.
type mcpRequest struct{ Body, Session string }

type mcpReply struct {
	Status        int
	Body, Session string
}

// fakeMcp is the connected server's mcp plugin, which answers the relay with
// what it was sent.
type fakeMcp struct{ got chan mcpRequest }

func (m fakeMcp) Relay(req mcpRequest) mcpReply {
	m.got <- req
	return mcpReply{Status: http.StatusOK, Body: "from the server: " + req.Body, Session: "server-session"}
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

	ginkgo.It("relays local agent calls through the MCP desktop part", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		appDir := shortTempDir(t)
		server := fakeMcp{got: make(chan mcpRequest, 1)}
		plugins := newClientPlugins(appDir, func(string, any) {}, desktopapi.NewPrompts(nil),
			desktopActions{server: connectToService(t, "mcp", server)})
		plugintest.InstallBuilt(t, plugins.store, "mcp", "../../plugins/mcp")
		ginkgo.DeferCleanup(plugins.host.Stop)

		// The part runs with no agent configs and no keychain of the user's, and
		// starts the relay at launch from the port it saved.
		plugintest.PrivateKeychain(t)
		t.Setenv("HOME", t.TempDir())
		for _, dir := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME"} {
			t.Setenv(dir, "")
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := l.Addr().(*net.TCPAddr).Port
		Expect(l.Close()).To(Succeed())
		data := filepath.Join(clientDir(appDir), "plugin-data", "mcp")
		Expect(os.MkdirAll(data, 0o700)).To(Succeed())
		saved := []byte(`{"port": ` + strconv.Itoa(port) + `, "manual": true}`)
		Expect(os.WriteFile(filepath.Join(data, "relay.json"), saved, 0o600)).To(Succeed())
		plugins.start(func() {})
		waitFor("the relay to wait for the server", func() bool {
			return strings.Contains(plugins.host.States()["mcp"].Message, "agents")
		})
		session := &serverSession{}
		conn := &Conn{plugins: plugins, client: session, serverPlugins: map[string]bool{}}
		agents := func(state string) {
			conn.deliver(session, host.StateEvent, json.RawMessage(`{"plugin":"agents","state":"`+state+`"}`))
		}
		agents("running")
		waitFor("the mcp desktop part to run", func() bool { return plugins.host.States()["mcp"].State == host.Running })

		agents("stopped")
		waitFor("the relay to pause", func() bool { return plugins.host.States()["mcp"].State == host.Stopped })
		agents("running")
		waitFor("the relay to resume", func() bool { return plugins.host.States()["mcp"].State == host.Running })

		// Switching away pauses the relay even if the old server sends a late event.
		conn.mu.Lock()
		conn.disconnectPlugins()
		conn.client = &serverSession{}
		conn.serverPlugins = map[string]bool{}
		conn.mu.Unlock()
		waitFor("the relay to pause on disconnect", func() bool { return plugins.host.States()["mcp"].State == host.Stopped })
		agents("running")
		Expect(conn.serverPlugins["agents"]).To(BeFalse(), "the previous server re-enabled the relay")
		session = conn.client
		agents("running")
		waitFor("the relay to follow the new server", func() bool { return plugins.host.States()["mcp"].State == host.Running })

		// The user's card copies this token for an agent set up by hand.
		var token string
		if out, desktop, err := plugins.call("mcp.RelayToken", nil); err != nil || !desktop {
			ginkgo.Fail(fmt.Sprintf("mcp.RelayToken = %s, on this computer: %v, %v", out, desktop, err))
		} else if err := json.Unmarshal(out.(json.RawMessage), &token); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		ctx, cancel := context.WithTimeout(specCtx, 5*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/mcp", strings.NewReader(`{"method":"tools/list"}`))
		Expect(err).NotTo(HaveOccurred())
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Mcp-Session-Id", "agent-session")
		resp, err := http.DefaultClient.Do(request)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		select {
		case got := <-server.got:
			Expect(got).To(Equal((mcpRequest{Body: `{"method":"tools/list"}`, Session: "agent-session"})))
		case <-ctx.Done():
			ginkgo.Fail("the request did not reach the server")
		}
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		Expect(string(body)).To(Equal(`from the server: {"method":"tools/list"}`))
		Expect(resp.Header.Get("Mcp-Session-Id")).To(Equal("server-session"))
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
