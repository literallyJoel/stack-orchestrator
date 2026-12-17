package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/catalogue"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Plugin compatibility", func() {
	ginkgo.It("keeps SSH servers while disabled and reconnects on enable", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		fakeSSH(t, greeting)
		command, remoteDir := remoteServer(t)
		conn, _ := withSSHPlugin(t, desktopapi.NewPrompts(nil))
		stopServer(t, conn.appDir)
		connection := &ConnectionService{c: conn}
		plugins := &ClientPluginService{p: conn.plugins, c: conn}

		staging, err := connection.SaveServer(sshServer("Staging", "staging", command))
		Expect(err).NotTo(HaveOccurred())
		Expect(connection.UseServer(staging.ID)).To(Succeed())
		startConnection(t, conn)
		session, err := conn.current(ctx)
		Expect(err).NotTo(HaveOccurred())

		// The connection drops while the plugin that reaches the server is off.
		Expect(plugins.Disable("ssh")).To(Succeed())
		session.Close()
		waitFor("the connection to wait for the plugin", func() bool {
			st := conn.State()
			return st.Status == "disconnected" && strings.Contains(st.Error, "ssh plugin")
		})
		if saved, err := connection.Servers(); err != nil || len(saved) != 1 || saved[0].ID != staging.ID {
			ginkgo.Fail(fmt.Sprintf("saved servers without the plugin = %+v, %v", saved, err))
		}

		Expect(plugins.Enable("ssh")).To(Succeed())
		waitFor("the server to reconnect", func() bool { return conn.State().Status == "connected" })
		info, err := (&ServerService{c: conn}).Info()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.AppDir).To(Equal(remoteDir))
	})

	ginkgo.It("groups plugins by whether they will still run after an app update", func() {
		plugin := func(id, desktopAPI string) *manifest.Manifest {
			return &manifest.Manifest{ID: id, Name: strings.ToUpper(id), Contracts: manifest.Contracts{DesktopAPI: desktopAPI}}
		}
		version := func(v, desktopAPI string) catalogue.Version {
			return catalogue.Version{
				Version:   v,
				Contracts: manifest.Contracts{DesktopAPI: desktopAPI},
				Archives:  map[string]catalogue.Archive{catalogue.Platform: {}},
			}
		}
		available := catalogue.Catalogue{Plugins: map[string][]catalogue.Version{
			"fixable": {version("1.0.0", "^0.1.0"), version("1.1.0", ">=0.1.0 <0.3.0"), version("2.0.0", "^0.2.0"), version("1.0.5", ">=0.1.0 <0.3.0"),
				{Version: "1.2.0", Contracts: manifest.Contracts{DesktopAPI: ">=0.1.0 <0.3.0"}}},
			"stuck": {version("1.0.0", "^0.1.0")},
		}}
		// This app is 0.1.x, so 2.0.0 of "fixable" is no fix to install first.
		runsHere := func(m *manifest.Manifest) []string { return m.Compatible(manifest.Contracts{DesktopAPI: "0.1.5"}) }

		got := unsupportedAfter("0.2.0", []*manifest.Manifest{
			plugin("fits", "^0.1.0 || ^0.2.0"), plugin("fixable", "^0.1.0"), plugin("stuck", "^0.1.0"), plugin("no-desktop", ""),
		}, available, runsHere)

		want := []UnsupportedPlugin{{ID: "fixable", Name: "FIXABLE", Fix: "1.1.0"}, {ID: "stuck", Name: "STUCK"}}
		Expect(got).To(HaveLen(len(want)))
		Expect(got[0]).To(Equal(want[0]))
		Expect(got[1]).To(Equal(want[1]))
	})

	ginkgo.It("reads the version and desktop API from the release", func(ctx ginkgo.SpecContext) {
		body := "0.4.0 0.1.5\n"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/missing" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
		}))
		defer srv.Close()

		if version, api, err := latestApp(ctx, srv.URL); err != nil || version != "0.4.0" || api != "0.1.5" {
			ginkgo.Fail(fmt.Sprintf("latestApp = %q, %q, %v", version, api, err))
		}
		if _, _, err := latestApp(ctx, srv.URL+"/missing"); err == nil {
			ginkgo.Fail("a release without desktop-api.txt was read")
		}
		body = "0.4.0\n"
		if _, _, err := latestApp(ctx, srv.URL); err == nil {
			ginkgo.Fail("a file without a desktop API version was read")
		}
	})
})
