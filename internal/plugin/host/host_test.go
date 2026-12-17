package host

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var fakePlugin []byte

var _ = ginkgo.BeforeSuite(func() {
	bin := filepath.Join(ginkgo.GinkgoT().TempDir(), "fake")
	out, err := exec.Command("go", "build", "-o", bin, "./testdata/fakeplugin").CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), "build the fake plugin: %s", out)
	fakePlugin, err = os.ReadFile(bin)
	Expect(err).NotTo(HaveOccurred())
})

// fastTiming keeps the protocol's order of events with shorter waits.
var fastTiming = timing{
	handshake:     5 * time.Second,
	ready:         5 * time.Second,
	healthEvery:   10 * time.Millisecond,
	healthTimeout: time.Second,
	stop:          2 * time.Second,
	backoffMin:    10 * time.Millisecond,
	backoffMax:    40 * time.Millisecond,
	backoffReset:  time.Hour,
}

// harness is a supervisor whose plugin "fake" runs the fake plugin in mode.
type harness struct {
	*Supervisor
	appDir string
	states chan Status
	logs   *syncBuffer
	// settings are the fake plugin's.
	settings *settings.Store
	// picked is the user's pick for each exclusive extension point.
	picked map[string]string
}

func newHarness(t testing.TB, mode string) *harness {
	t.Helper()
	return newPartHarness(t, ServerPart, mode)
}

// newPartHarness is a harness whose supervisor runs part, as the server or the
// desktop app does. The fake plugin is that part; the manifest's other part
// names a program that does not exist, so running it would crash.
func newPartHarness(t testing.TB, part Part, mode string) *harness {
	t.Helper()
	// Not t.TempDir: the socket path must fit the system's limit on macOS.
	appDir, err := os.MkdirTemp("", "host-")
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() { _ = os.RemoveAll(appDir) })

	st := store.Open(appDir)
	fake, missing := fmt.Sprintf(`["bin/fake", %q]`, mode), `["bin/missing"]`
	server, desktop, target := fake, missing, settings.Server
	if part == DesktopPart {
		server, desktop, target = missing, fake, settings.Desktop
	}
	archive := filepath.Join(t.TempDir(), "fake.zip")
	sum := writeArchive(t, archive, map[string][]byte{
		"plugin.json": fmt.Appendf(nil, `{"id": "fake", "name": "Fake", "version": "1.0.0",
			"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0", "desktopApi": "^0.1.0"},
			"settings": {"type": "object", "properties": {"greeting": {"type": "string"}}},
			"methods": [{"name": "fake.Echo", "description": "Returns its argument.", "params": [{"name": "value", "schema": {}}], "result": {}}],
			"mcp": {"tools": [{"name": "fake.echo_tool", "description": "Returns its input.", "input": {"type": "object"}, "badge": "read"}]},
			"dependencies": {"optional": ["owner"]},
			"features": [{"id": "withOwner", "label": "With owner", "plugins": ["owner"]}],
			"contributes": [{"point": "owner.point", "version": "^1.0.0"}, {"point": "core.gate", "version": "^0.1.0"}, {"point": "core.swapStrategy", "version": "^0.1.0"}],
			"gates": [{"point": "stack.beforeUp"}, {"point": "swap.healthy", "timeout": 1}, {"point": "swap.beforeSwitch"}],
			"strategy": {"name": "Fake swap", "requires": {"healthcheck": true}},
			"server": {"command": %s},
			"desktop": {"command": %s, "methods": [{"name": "fake.Relay", "description": "Calls the app's method with the arguments."}]}}`, server, desktop),
		"bin/fake": fakePlugin,
	})
	if _, _, err := st.Install(archive, sum, nil); err != nil {
		ginkgo.Fail(fmt.Sprint(err))
	}
	Expect(st.SetEnabled("fake", true)).To(Succeed())

	h := &harness{appDir: appDir, states: make(chan Status, 100), logs: &syncBuffer{}, picked: map[string]string{}}
	h.settings = settings.Open(appDir, st, target)
	h.Supervisor = New(appDir, part, st, h.settings, func(point string) (string, error) { return h.picked[point], nil }, func(name string, data any) {
		if name == StateEvent {
			h.states <- data.(Status)
		}
	})
	h.log = slog.New(slog.NewTextHandler(h.logs, nil))
	h.timing = fastTiming
	t.Cleanup(h.Stop)
	return h
}

func writeArchive(t testing.TB, path string, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		Expect(err).NotTo(HaveOccurred())
		Expect(w.Write(data)).Error().NotTo(HaveOccurred())
	}
	Expect(zw.Close()).To(Succeed())
	Expect(os.WriteFile(path, buf.Bytes(), 0o600)).To(Succeed())
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

// expect reads the next states and checks them, returning the last.
func (h *harness) expect(t testing.TB, want ...State) Status {
	t.Helper()
	var got Status
	for _, w := range want {
		select {
		case got = <-h.states:
		case <-time.After(10 * time.Second):
			ginkgo.Fail(fmt.Sprintf("no state after %v, want %s", got, w))
		}
		Expect(got.Plugin).To(Equal("fake"))
		Expect(got.State).To(Equal(w))
	}
	return got
}

// syncBuffer is a bytes.Buffer that the supervisor's goroutines can log to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// expectLog waits for the fake plugin to log a line with all of parts.
func (h *harness) expectLog(t testing.TB, parts ...string) {
	t.Helper()
	matches := make([]OmegaMatcher, len(parts))
	for i, part := range parts {
		matches[i] = ContainSubstring(part)
	}
	Eventually(func() []string { return h.Logs("fake", LogLimit) }, 10*time.Second, 10*time.Millisecond).Should(ContainElement(And(matches...)))
}

// appClient connects an app to a server that forwards its unknown methods to
// the plugins, as the real server does.
func appClient(t testing.TB, h *harness, onEvent func(string, json.RawMessage)) *rpc.Client {
	t.Helper()
	srv := rpc.NewServer(func() rpc.Hello { return rpc.Hello{Protocol: rpc.Protocol} })
	srv.Forward(h.Call)
	record := h.emit
	h.emit = func(name string, data any) {
		record(name, data)
		srv.Broadcast(name, data)
	}
	a, b := net.Pipe()
	go srv.ServeConn(a)
	c, err := rpc.NewClient(t.Context(), b, onEvent)
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(c.Close)
	return c
}

func rpcCode(err error) int {
	if e, ok := errors.AsType[*rpc.Error](err); ok {
		return e.Code
	}
	return 0
}

var _ = ginkgo.Describe("Plugin supervisor", func() {
	ginkgo.It("starts enabled plugins and requests a graceful stop", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)
		runDir := filepath.Join(h.appDir, "run", "plugins")
		if info, err := os.Stat(runDir); err != nil || info.Mode().Perm() != 0o700 {
			ginkgo.Fail(fmt.Sprintf("run folder: %v, %v", info, err))
		}
		// Only one connection is accepted, so the socket is gone once it is made.
		Expect(os.Stat(filepath.Join(runDir, "fake.sock"))).Error().To(MatchError(fs.ErrNotExist))

		h.Stop()
		h.expect(t, Stopped)
		logs := h.logs.String()
		// The plugin logs the socket's mode from stdout as a plain line, and
		// $/stop as a slog JSON record.
		for _, want := range []string{
			`level=INFO msg="socket mode 600" plugin=fake`,
			`level=INFO msg="data mode 700" plugin=fake`,
			"level=INFO msg=stopping plugin=fake asked=true",
		} {
			Expect(logs).To(ContainSubstring(want))
		}
	})

	ginkgo.It("rejects incompatible handshakes without retrying", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "old-protocol")
		h.Start()
		h.expect(t, Starting)
		got := h.expect(t, Incompatible)
		Expect(got.Message).To(ContainSubstring(`protocol "0.0.1"`))
		h.mu.Lock()
		p := h.plugins["fake"]
		h.mu.Unlock()
		select {
		case <-p.done: // supervision ended rather than restarting
		case <-time.After(5 * time.Second):
			ginkgo.Fail("still supervised")
		}
	})

	ginkgo.It("closes connections with an invalid token", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "wrong-token")
		h.Start()
		h.expect(t, Starting)
		got := h.expect(t, Crashed)
		Expect(got.Message).To(Equal("the connection did not send the launch token"))
	})

	ginkgo.It("restarts a crashed plugin", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "crash")
		h.Start()
		h.expect(t, Starting, Running)
		got := h.expect(t, Crashed)
		Expect(got.Message).To(Equal("the plugin exited: exit status 3"))
		h.expect(t, Starting, Running, Crashed)
	})

	ginkgo.It("stops on disable and starts on enable", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)

		Expect(h.Disable("fake")).To(Succeed())
		h.expect(t, Stopped)
		if st, err := h.store.State(); err != nil || st["fake"].Enabled {
			ginkgo.Fail(fmt.Sprintf("state after Disable = %+v, %v", st, err))
		}

		Expect(h.Enable("fake")).To(Succeed())
		h.expect(t, Starting, Running)
		if st, err := h.store.State(); err != nil || !st["fake"].Enabled {
			ginkgo.Fail(fmt.Sprintf("state after Enable = %+v, %v", st, err))
		}
	})

	ginkgo.It("checks the connecting process", func() {
		dir, err := os.MkdirTemp("", "peer-")
		Expect(err).NotTo(HaveOccurred())
		ginkgo.DeferCleanup(func() { _ = os.RemoveAll(dir) })
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = l.Close() }()
		client, err := net.Dial("unix", filepath.Join(dir, "s"))
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = client.Close() }()
		conn, err := l.AcceptUnix()
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = conn.Close() }()

		Expect(checkPeer(conn, os.Getpid())).To(Succeed())
		if _, err := peerPID(conn); err == nil {
			Expect(checkPeer(conn, os.Getpid()+1)).NotTo(BeNil(), "another PID passed")
		}
	})

	ginkgo.It("reports live state and logs", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)

		Expect(h.States()["fake"].State).To(Equal(Running))
		// Process output can arrive after the Running state.
		h.expectLog(t, "socket mode 600")
		Expect(h.Logs("fake", 1)).To(HaveLen(1))
		Expect(h.Logs("nope", 10)).To(BeEmpty())
	})

	ginkgo.It("keeps the most recent log lines", func() {
		var r logRing
		for i := range LogLimit + 5 {
			_, _ = fmt.Fprintf(&r, "line %d\n", i)
		}
		got := r.last(LogLimit * 2)
		Expect(got).To(HaveLen(LogLimit))
		Expect(got[0]).To(Equal("line 5"))
		Expect(got[len(got)-1]).To(Equal(fmt.Sprintf("line %d", LogLimit+4)))
		if got := r.last(2); len(got) != 2 || got[0] != fmt.Sprintf("line %d", LogLimit+3) {
			ginkgo.Fail(fmt.Sprintf("last(2) = %q", got))
		}
	})

	ginkgo.It("stops and removes a plugin and its directory", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)

		Expect(h.Remove("fake")).To(Succeed())
		h.expect(t, Stopped)
		Expect(os.Stat(filepath.Join(h.runDir(), "fake"))).Error().To(MatchError(fs.ErrNotExist))
	})

	ginkgo.It("identifies the calling plugin to the core", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "call-core")
		callers := make(chan identity.Caller, 1)
		h.API().Handle("test.call", func(ctx context.Context) { callers <- identity.CallerFrom(ctx) })
		h.Start()
		h.expect(t, Starting, Running)
		Expect(<-callers).To(Equal(identity.Plugin("fake")))
	})

	ginkgo.It("delivers settings at startup and on change", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		Expect(h.settings.Set("fake", map[string]any{"greeting": "first-greeting"})).To(Succeed())
		h.Start()
		h.expect(t, Starting, Running)
		h.expectLog(t, `handshake result`, "first-greeting")

		Expect(h.settings.Set("fake", map[string]any{"greeting": "second-greeting"})).To(Succeed())
		h.expectLog(t, `settings.changed`, "second-greeting")
	})

	ginkgo.It("delivers settings saved during the handshake", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "wait-handshake")
		path := filepath.Join(h.appDir, "gate")
		gate, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		Expect(err).NotTo(HaveOccurred())
		defer gate.Close()
		t.Setenv("FAKE_HANDSHAKE_GATE", path)
		Expect(gate.SetDeadline(time.Now().Add(5 * time.Second))).To(Succeed())
		h.Start()
		conn, err := gate.AcceptUnix()
		Expect(err).NotTo(HaveOccurred())
		defer conn.Close()
		for _, greeting := range []string{"first", "latest"} {
			Expect(h.settings.Set("fake", map[string]any{"greeting": greeting})).To(Succeed())
		}
		Expect(conn.Write([]byte{1})).Error().NotTo(HaveOccurred())
		h.expect(t, Starting, Running)
		h.expectLog(t, "settings.changed", "latest")
	})

	ginkgo.It("routes app calls to the running plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		app := appClient(t, h, nil)
		h.Start()
		h.expect(t, Starting, Running)

		var got string
		if err := app.Call(ctx, "fake.Echo", &got, "hello"); err != nil || got != "hello" {
			ginkgo.Fail(fmt.Sprintf("fake.Echo = %q, %v", got, err))
		}
		if err := app.Call(ctx, "fake.Unlisted", nil); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("an unlisted method: %v", err))
		}
		if err := app.Call(ctx, "nobody.Echo", nil); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("an unknown plugin: %v", err))
		}
	})

	ginkgo.It("forwards tool input to the running plugin", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)

		got, err := h.CallTool(ctx, "fake.echo_tool", map[string]any{"a": 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal(`{"a":1}`))
		// A listed method is not a tool, and the other way round.
		if _, err := h.CallTool(ctx, "fake.Echo", nil); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("a method called as a tool: %v", err))
		}
		if _, err := h.Call(ctx, "fake.echo_tool", nil); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("a tool called as a method: %v", err))
		}
		if ms := h.RunningManifests(); len(ms) != 1 || ms[0].ID != "fake" {
			ginkgo.Fail(fmt.Sprintf("running = %v", ms))
		}
		Expect(h.Disable("fake")).To(Succeed())
		h.expect(t, Stopped)
		if _, err := h.CallTool(ctx, "fake.echo_tool", nil); rpcCode(err) != rpc.CodeNotRunning || len(h.RunningManifests()) != 0 {
			ginkgo.Fail(fmt.Sprintf("after disable: %v, %v", err, h.RunningManifests()))
		}
	})

	ginkgo.It("explains why a plugin is unavailable", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		app := appClient(t, h, nil)
		h.Start()
		h.expect(t, Starting, Running)
		Expect(h.Disable("fake")).To(Succeed())
		h.expect(t, Stopped)

		err := app.Call(ctx, "fake.Echo", nil, "hello")
		rpcErr, ok := errors.AsType[*rpc.Error](err)
		Expect(ok).To(BeTrue())
		Expect(rpcErr.Code).To(Equal(rpc.CodeNotRunning))
		Expect(string(rpcErr.Data)).To(Equal(`{"plugin":"fake","state":"stopped"}`))
	})

	ginkgo.It("reports an installed plugin as stopped before startup", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		app := appClient(t, h, nil)

		err := app.Call(ctx, "fake.Echo", nil, "hello")
		rpcErr, ok := errors.AsType[*rpc.Error](err)
		Expect(ok).To(BeTrue())
		Expect(rpcErr.Code).To(Equal(rpc.CodeNotRunning))
		Expect(string(rpcErr.Data)).To(Equal(`{"plugin":"fake","state":"stopped"}`))
		if err := app.Call(ctx, "nobody.Echo", nil); rpcCode(err) != rpc.CodeMethodNotFound {
			ginkgo.Fail(fmt.Sprintf("not installed: %v", err))
		}
	})

	ginkgo.It("limits calls to declared dependencies", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "ok")
		h.Start()
		h.expect(t, Starting, Running)
		h.setLive("undeclared", &live{m: &manifest.Manifest{}})
		h.setLive("optional", &live{m: &manifest.Manifest{Dependencies: manifest.Dependencies{Optional: []manifest.Dependency{{ID: "fake"}}}}})
		h.setLive("required", &live{m: &manifest.Manifest{Dependencies: manifest.Dependencies{Required: []manifest.Dependency{{ID: "fake"}}}}})
		args := []json.RawMessage{json.RawMessage(`"hi"`)}

		call := func(caller string) (json.RawMessage, error) {
			return h.Call(identity.WithCaller(ctx, identity.Plugin(caller)), "fake.Echo", args)
		}
		if _, err := call("undeclared"); rpcCode(err) != rpc.CodeNotAllowed {
			ginkgo.Fail(fmt.Sprintf("an undeclared dependency: %v", err))
		}
		for _, caller := range []string{"optional", "required"} {
			if got, err := call(caller); err != nil || string(got) != `"hi"` {
				ginkgo.Fail(fmt.Sprintf("%s: %s, %v", caller, got, err))
			}
		}
	})

	ginkgo.It("lets plugins report and clear warnings while serving calls", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "limited")
		h.Start()
		limited := h.expect(t, Starting, Running, Running)
		Expect(limited.Message).To(Equal("Waiting for the network"))
		Expect(h.States()["fake"]).To(Equal(limited))
		got, err := h.Call(ctx, "fake.Echo", []json.RawMessage{json.RawMessage(`"hello"`)})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal(`"hello"`))
		if healthy := h.expect(t, Running); healthy.Message != "" || h.States()["fake"] != healthy {
			ginkgo.Fail(fmt.Sprintf("warning did not clear: %+v", healthy))
		}
	})

	ginkgo.It("preserves event names on delivery to the app", func() {
		t := ginkgo.GinkgoTB()
		h := newHarness(t, "events")
		got := make(chan string, 10)
		appClient(t, h, func(name string, _ json.RawMessage) {
			if name != StateEvent {
				got <- name
			}
		})
		h.Start()
		h.expect(t, Starting, Running)

		// The plugin sends other.tick before each fake.tick, so two fake.ticks
		// without it in between mean the core dropped it.
		for range 2 {
			var name string
			select {
			case name = <-got:
			case <-time.After(3 * time.Second):
				ginkgo.Fail(fmt.Sprintf("no event; log:\n%s", h.logs))
			}
			Expect(name).To(Equal("fake.tick"))
		}
	})

	ginkgo.It("accepts only supported handshake protocols", func() {
		m := &manifest.Manifest{ID: "p", Version: "1.0.0"}
		for protocol, ok := range map[string]bool{provides.Protocol: true, "0.2.0": false, "0.0.1": false, "later": false} {
			if err := checkHandshake(m, "p", "1.0.0", protocol); (err == nil) != ok {
				ginkgo.Fail(fmt.Sprintf("protocol %s: %v", protocol, err))
			}
		}
	})

	ginkgo.It("offers each part its own API on the correct host", func() {
		t := ginkgo.GinkgoTB()
		for part, offers := range map[Part]string{ServerPart: "coreApi", DesktopPart: "desktopApi"} {
			h := newPartHarness(t, part, "ok")
			h.Start()
			h.expect(t, Starting, Running)
			h.expectLog(t, "handshake result", provides.Protocol)
			for _, line := range h.Logs("fake", LogLimit) {
				if strings.Contains(line, "handshake result") && (strings.Contains(line, "coreApi") != (offers == "coreApi") ||
					strings.Contains(line, "desktopApi") != (offers == "desktopApi")) {
					ginkgo.Fail(fmt.Sprintf("part %d: %s", part, line))
				}
			}
			h.Stop()
		}
	})

	ginkgo.It("restarts a crashed desktop part", func() {
		t := ginkgo.GinkgoTB()
		h := newPartHarness(t, DesktopPart, "crash")
		h.Start()
		h.expect(t, Starting, Running, Crashed, Starting, Running, Crashed)
	})
})
