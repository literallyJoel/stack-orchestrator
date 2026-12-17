package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// TestMain lets the test binary stand in for the app's binary, which runs as
// its own server with "serve", and on a remote machine with "dial".
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && (os.Args[1] == "serve" || os.Args[1] == "dial") {
		os.Exit(server.Main("test-server", os.Args[1:2]))
	}
	os.Exit(m.Run())
}

func shortTempDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "so-")
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() {
		Expect(os.RemoveAll(dir)).To(Succeed())
	})
	return dir
}

func stopServer(t testing.TB, appDir string) {
	t.Helper()
	t.Cleanup(func() {
		conn, err := server.Dial(appDir)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		client, err := rpc.NewClient(ctx, conn, nil)
		if err != nil {
			ginkgo.Fail(fmt.Sprint(err))
			return
		}
		defer client.Close()
		Expect(client.Call(ctx, "ServerService.Stop", nil, true)).To(Succeed())
		Expect(server.WaitStopped(ctx, appDir)).To(Succeed())
	})
}

func startConnection(t testing.TB, conn *Conn) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.loop(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func waitFor(what string, ok func() bool) {
	ginkgo.GinkgoHelper()
	Eventually(ok, 20*time.Second, 50*time.Millisecond).Should(BeTrue(), "waiting for %s", what)
}

var _ = ginkgo.Describe("Desktop connection", func() {
	ginkgo.It("starts the local server and reconnects", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortTempDir(t)
		t.Setenv("STACK_ORCHESTRATOR_DIR", appDir)
		stopServer(t, appDir)

		conn := newConn(appDir)
		startConnection(t, conn)

		settings := &SettingsService{c: conn}
		view, err := settings.Get()
		Expect(err).NotTo(HaveOccurred())
		Expect(view.WorkspaceRoot).To(Equal(""))
		Expect(view.Stacks).NotTo(BeNil())
		if st := conn.State(); st.Status != "connected" || st.Label != "this computer" {
			ginkgo.Fail(fmt.Sprintf("local connection state = %+v", st))
		}

		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		firstStart := info.StartedAt
		// The server outlives this client: it is a separate process.
		Expect(info.AppDir).To(Equal(appDir))

		Expect((&ServerService{c: conn}).Stop(false)).To(Succeed())
		// The app notices, starts a new server and carries on.
		waitFor("a new server", func() bool {
			info, err := (&ServerService{c: conn}).Info()
			return err == nil && info.StartedAt.After(firstStart)
		})
	})

	ginkgo.It("delivers events with their original types", func() {
		t := ginkgo.GinkgoTB()
		conn := newConn(t.TempDir())
		conn.client = &serverSession{}
		var got any
		conn.onEvent = func(_ serverSession, name string, data any) { got = data }
		raw, err := json.Marshal(jobs.Info{ID: "j1", Status: jobs.Succeeded})
		Expect(err).NotTo(HaveOccurred())
		conn.deliver(conn.client, jobs.UpdateEvent, raw)
		if info, ok := got.(jobs.Info); !ok || info.ID != "j1" || info.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("event data = %#v", got))
		}
		// A plugin's event has no type in the core, so it arrives as its JSON.
		got = nil
		conn.deliver(conn.client, "mcp.changed", raw)
		if data, ok := got.(json.RawMessage); !ok || string(data) != string(raw) {
			ginkgo.Fail(fmt.Sprintf("a plugin's event arrived as %#v", got))
		}
	})
})
