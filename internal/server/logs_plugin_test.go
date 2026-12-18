package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Logs plugin", func() {
	ginkgo.It("allows only aggregate reads on dashboard-only connections", func() {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		manifest, err := os.ReadFile("../../plugins/logs/plugin.json")
		Expect(err).NotTo(HaveOccurred())
		_, _, err = srv.installedPlugins.InstallFile(writePluginArchive(t, string(manifest), nil), nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(srv.installedPlugins.SetEnabled("logs", true)).To(Succeed())
		for _, user := range []string{"vic", "bo", "cy"} {
			_, err := forwardAs(t, srv, user, "logs.Volume")
			Expect(isRefused(err)).To(BeFalse())
			for _, name := range []string{"logs.Search", "logs.Recent"} {
				_, err := forwardAs(t, srv, user, name)
				Expect(isRefused(err)).To(BeTrue(), "%s as %s", name, user)
			}
		}
	})

	ginkgo.It("correlates an existing deployment and keeps working after the source is disabled", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		now := time.Now().UTC().Add(-time.Minute)
		db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test-only" || r.FormValue("query") != `project:="shop-prod"` {
				http.Error(w, "bad query", 400)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/hits") {
				fmt.Fprint(w, `{"hits":[]}`)
				return
			}
			fmt.Fprintf(w, `{"_time":%q,"project":"shop-prod","_msg":"request served","service":"shop"}`, now.Add(time.Second).Format(time.RFC3339Nano))
		}))
		defer db.Close()
		plugintest.Build(t, "../../plugins/logs")
		plugintest.Build(t, "../../plugins/deploy")
		plugintest.PrivateKeychain(t)
		srv, plugins := serverWithRollout(t, now)
		installBuiltPluginOn(t, plugins, "logs")
		Expect(plugins.SetSettings("logs", map[string]any{"endpoint": db.URL, "token": "test-only"})).To(Succeed())
		Expect(plugins.Restart("logs")).To(Succeed())
		waitForState(plugins, "logs", host.Running)
		search := func() ([]logging.Entry, error) {
			out, err := srv.plugins.Call(ctx, "logs.Search", []json.RawMessage{json.RawMessage(`{"stack":"prod","seconds":900}`)})
			if err != nil {
				return nil, err
			}
			var result struct{ Entries []logging.Entry }
			err = json.Unmarshal(out, &result)
			return result.Entries, err
		}
		Eventually(search, 5*time.Second).Should(HaveLen(2))
		entries, err := search()
		Expect(err).NotTo(HaveOccurred())
		Expect(entries[0].Source).To(Equal("deploy"))
		Expect(entries[0].Marker).To(Equal("Deployment"))
		Expect(entries[0].Message).To(Equal("rollout v5 failed"))
		Expect(entries[1].Message).To(Equal("request served"))
		Expect(plugins.Disable("deploy")).To(Succeed())
		Eventually(search, 5*time.Second).Should(HaveExactElements(HaveField("Message", "request served")))
		Expect(plugins.Enable("deploy")).To(Succeed())
		Eventually(search, 5*time.Second).Should(HaveLen(2))
	})
})
