package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn"
	"tailscale.com/tailcfg"
)

type fakeWhoIs struct {
	who *apitype.WhoIsResponse
	err error
}

func (f fakeWhoIs) WhoIs(context.Context, string) (*apitype.WhoIsResponse, error) {
	return f.who, f.err
}

var _ = ginkgo.Describe("Tailnet HTTPS", func() {
	ginkgo.It("keeps secrets out of warnings for bad settings or unreadable state", func() {
		dir := ginkgo.GinkgoTB().TempDir()
		_, err := node(dir, settings{Hostname: " ", AuthKey: "secret"})
		Expect(err).To(MatchError(And(ContainSubstring("hostname"), Not(ContainSubstring("secret")))))
		Expect(os.WriteFile(filepath.Join(dir, "tailscaled.state"), []byte("corrupt"), 0o600)).To(Succeed())
		_, err = node(dir, settings{Hostname: "shop", AuthKey: "secret"})
		Expect(err).To(MatchError(And(ContainSubstring("saved state"), Not(ContainSubstring("secret")))))
	})

	ginkgo.It("still requires a key after an interrupted first join, but resumes a saved profile without one", func() {
		dir := ginkgo.GinkgoTB().TempDir()
		cfg := settings{Hostname: "shop"}
		_, err := node(dir, cfg)
		Expect(err).To(MatchError(ContainSubstring("auth key")))
		joining, err := node(dir, settings{Hostname: "shop", AuthKey: " key "})
		Expect(err).NotTo(HaveOccurred())
		Expect(joining.AuthKey).To(Equal("key"))
		Expect(joining.Store.WriteState(ipn.MachineKeyStateKey, []byte("machine"))).To(Succeed())
		_, err = node(dir, cfg)
		Expect(err).To(MatchError(ContainSubstring("auth key")))
		Expect(joining.Store.WriteState(ipn.CurrentProfileStateKey, []byte("profile-1"))).To(Succeed())
		server, err := node(dir, cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(server.Dir).To(Equal(dir))
		Expect(server.Hostname).To(Equal("shop"))
	})

	named := &apitype.WhoIsResponse{Node: &tailcfg.Node{}, UserProfile: &tailcfg.UserProfile{LoginName: "ana@example.com"}}
	ginkgo.DescribeTable("uses only the device login",
		func(lc fakeWhoIs, want string) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "100.64.0.7:5000"
			r.Header.Set("X-Forwarded-User", "owner")
			Expect(tailnetUser(lc)(r)).To(Equal(want))
		},
		ginkgo.Entry("a user device", fakeWhoIs{who: named}, "ana@example.com"),
		ginkgo.Entry("an unknown address", fakeWhoIs{err: errors.New("no match")}, ""),
		ginkgo.Entry("a tagged device with a profile", fakeWhoIs{who: &apitype.WhoIsResponse{
			Node: &tailcfg.Node{Tags: []string{"tag:server"}}, UserProfile: named.UserProfile,
		}}, ""),
		ginkgo.Entry("a device with no user", fakeWhoIs{who: &apitype.WhoIsResponse{Node: named.Node}}, ""),
	)

	ginkgo.It("only serves a single active contributor and releases the node before a switch", func(spec ginkgo.SpecContext) {
		ctx, cancel := context.WithCancel(spec)
		defer cancel()
		changes := make(chan struct{})
		snapshot := make(chan []string)
		events := make(chan string, 10)
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchServices(ctx, changes, func() ([]string, error) { return <-snapshot, nil },
				func(ctx context.Context, id string) {
					events <- "start " + id
					<-ctx.Done()
					events <- "stop " + id
				}, func(message string) { events <- message })
		}()
		update := func(ids ...string) {
			Eventually(changes).Should(BeSent(struct{}{}))
			Eventually(snapshot).Should(BeSent(ids))
		}
		update()
		Eventually(events).Should(Receive(ContainSubstring("Enable a plugin")))
		update("reports")
		Eventually(events).Should(Receive(Equal("start reports")))
		update("reports")
		update("reports", "demo")
		Eventually(events).Should(Receive(Equal("stop reports")))
		Eventually(events).Should(Receive(ContainSubstring("More than one")))
		update("demo")
		Eventually(events).Should(Receive(Equal("start demo")))
		cancel()
		Eventually(done, time.Second).Should(BeClosed())
		Expect(events).To(Receive(Equal("stop demo")))
	})
})
