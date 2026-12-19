package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing/fstest"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/authhttp"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Authenticated HTTP socket", func() {
	const user = "ana@example.com"
	const header = "X-Stack-Orchestrator-User"
	var dir string
	ginkgo.BeforeEach(func() {
		// Keep the socket name short enough for macOS.
		var err error
		dir, err = os.MkdirTemp("/tmp", "http-")
		Expect(err).NotTo(HaveOccurred())
		ginkgo.DeferCleanup(os.RemoveAll, dir)
	})

	ginkgo.It("uses the verified login for calls and retains the browser origin check", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		core := &fakeCore{}
		w := newWeb(core, fstest.MapFS{}, func() settings {
			return settings{
				Roles:          webaccess.Roles{Viewers: []string{user}},
				TrustedProxies: []string{"127.0.0.1"}, UserHeader: "X-User",
			}
		})
		Expect(w.listen(ctx, dir, nil)).To(Succeed())
		proxy, err := authhttp.Proxy(ctx, dir, func(*http.Request) string { return user })
		Expect(err).NotTo(HaveOccurred())
		srv := httptest.NewServer(proxy)
		defer srv.Close()
		_, resp, err := dial(t, srv, "https://evil.example")
		Expect(err).To(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(http.StatusForbidden))
		got := callOver(t, srv, 1, "JobService.List")
		Expect(got.Error).To(BeNil())
		Expect(core.users).To(Equal([]string{user}))
	})

	ginkgo.It("never turns missing, spoofed or unlisted identities into the local owner", func(ctx ginkgo.SpecContext) {
		w := newWeb(&fakeCore{}, fstest.MapFS{}, func() settings {
			return settings{Roles: webaccess.Roles{Admins: []string{owner}, Viewers: []string{user}}}
		})
		Expect(w.listen(ctx, dir, nil)).To(Succeed())
		for _, login := range []string{"", "owner", " owner ", "stranger", user} {
			proxy, err := authhttp.Proxy(ctx, dir, func(*http.Request) string { return login })
			Expect(err).NotTo(HaveOccurred())
			req := httptest.NewRequest("GET", "/access.json", nil)
			req.Header.Set("Connection", header)
			req.Header.Add(header, user)
			req.Header.Add(header, owner)
			req.Header.Set("X-Forwarded-User", owner)
			rec := httptest.NewRecorder()
			proxy.ServeHTTP(rec, req)
			if login == user {
				Expect(rec.Code).To(Equal(http.StatusOK))
			} else {
				Expect(rec.Code).To(Equal(http.StatusForbidden))
			}
		}
	})

	ginkgo.It("keeps local access available if the private socket cannot be created", func(ctx ginkgo.SpecContext) {
		path := filepath.Join(dir, "http.sock")
		Expect(os.WriteFile(path, []byte("keep"), 0o600)).To(Succeed())
		w := newWeb(&fakeCore{}, fstest.MapFS{}, ownerSettings)
		var warning string
		Expect(w.listen(ctx, dir, func(s string) error { warning = s; return nil })).To(Succeed())
		Expect(warning).To(ContainSubstring("Local access"))
		Expect(os.ReadFile(path)).To(Equal([]byte("keep")))
		_, err := authhttp.Proxy(ctx, dir, func(*http.Request) string { return user })
		Expect(err).To(HaveOccurred())
	})

	ginkgo.It("never falls back to local access if the service stops after startup", func(ctx ginkgo.SpecContext) {
		listener, err := authhttp.Listen(dir)
		Expect(err).NotTo(HaveOccurred())
		proxy, err := authhttp.Proxy(ctx, dir, func(*http.Request) string { return user })
		Expect(err).NotTo(HaveOccurred())
		Expect(listener.Close()).To(Succeed())
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest("GET", "/access.json", nil))
		Expect(rec.Code).To(Equal(http.StatusBadGateway))
	})

	ginkgo.It("refuses a data directory accessible to other users", func(ctx ginkgo.SpecContext) {
		Expect(os.Chmod(dir, 0o755)).To(Succeed())
		_, err := authhttp.Listen(dir)
		Expect(err).To(HaveOccurred())
		_, err = authhttp.Proxy(ctx, dir, func(*http.Request) string { return user })
		Expect(err).To(HaveOccurred())
	})
})
