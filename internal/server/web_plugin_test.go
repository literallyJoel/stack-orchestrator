package server

import (
	"encoding/json"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Web plugin", func() {
	// This spec installs the web plugin as it would be released and drives its
	// /rpc as a browser on this machine would: the call reaches the server's
	// services, a change is audited under the web user, and the server's events
	// come back over the socket.
	ginkgo.It("forwards browser calls through the core", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		exe := plugintest.Build(t, "../../plugins/web")
		manifest, err := os.ReadFile("../../plugins/web/plugin.json")
		Expect(err).NotTo(HaveOccurred())
		srv := New(shortDir(t), nil)
		srv.Start()
		ginkgo.DeferCleanup(srv.Stop)
		call := func(method string, args ...any) json.RawMessage {
			t.Helper()
			raw := make([]json.RawMessage, len(args))
			for i, a := range args {
				raw[i], _ = json.Marshal(a)
			}
			out, err := srv.RPC.Call(ctx, method, raw)
			Expect(err).NotTo(HaveOccurred())
			return out
		}

		l, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		call("PluginService.InstallFile", writePluginArchive(t, string(manifest), map[string][]byte{"bin/web": exe}))
		call("PluginService.SetSettings", "web", map[string]any{"port": port})
		call("PluginService.Enable", "web")

		// The plugin listens once it is running; wait for the socket to take a browser.
		var conn *websocket.Conn
		url := "ws://127.0.0.1:" + strconv.Itoa(port) + "/rpc"
		Eventually(func() error {
			conn, _, err = websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: map[string][]string{"Origin": {"http://127.0.0.1:" + strconv.Itoa(port)}}})
			return err
		}, 15*time.Second, 50*time.Millisecond).Should(Succeed())
		defer func() { _ = conn.CloseNow() }()

		Expect(wsjson.Write(ctx, conn, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "JobService.Cancel", "params": []string{"no-such-job"}})).To(Succeed())
		// Events the server sends meanwhile arrive on the same socket.
		var reply struct {
			ID    uint64
			Error struct{ Message string }
		}
		for reply.ID != 1 {
			Expect(wsjson.Read(ctx, conn, &reply)).To(Succeed())
		}
		Expect(reply.Error.Message).NotTo(BeEmpty(), "cancelling a job that does not exist succeeded")

		entries, err := srv.tools.recentAudit(10)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).NotTo(BeEmpty())
		Expect(entries[0].Caller).To(Equal("web:owner"))
		Expect(entries[0].Tool).To(Equal("JobService.Cancel"))
		Expect(entries[0].Result).To(Equal(approvals.ResultFailed))

		srv.Deps.Emit("test.ping", map[string]int{"n": 1})
		var event struct {
			Method string
			Params struct{ Name string }
		}
		for event.Params.Name != "test.ping" {
			Expect(wsjson.Read(ctx, conn, &event)).To(Succeed())
		}
	})
})
