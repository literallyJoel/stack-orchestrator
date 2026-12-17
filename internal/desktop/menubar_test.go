package desktop

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var _ = ginkgo.Describe("Server menu", func() {
	ginkgo.Context("offers only usable actions", func() {
		for _, tc := range []struct {
			name   string
			update *ServerUpdate
			want   string
		}{
			{"no update", nil, "No stack selected"},
			{"compatible", &ServerUpdate{}, "No stack selected"},
			{"server required", &ServerUpdate{Required: true}, "The server on this computer needs an update"},
			{"app required", &ServerUpdate{Required: true, UpdateApp: true}, "Stack Orchestrator needs an update"},
		} {
			ginkgo.It(tc.name, func() {
				t := ginkgo.GinkgoTB()
				dir := shortTempDir(t)
				t.Setenv("STACK_ORCHESTRATOR_DIR", dir)
				stopServer(t, dir)
				conn := newConn(dir)
				startConnection(t, conn)
				Expect((&SettingsService{c: conn}).Get()).Error().NotTo(HaveOccurred())

				conn.mu.Lock()
				conn.state.Update = tc.update
				conn.mu.Unlock()
				menu := application.NewMenu()
				defer menu.Destroy()
				populateMenu(nil, conn, menu, nil)
				Expect(menu.FindByLabel(tc.want)).NotTo(BeNil())
				Expect(menu.FindByLabel("Connect MCP agent")).To(BeNil(), "offered to connect an agent without the MCP plugin")
			})
		}
	})
})
