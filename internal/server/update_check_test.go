package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/release"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// githubLatest is a GitHub whose latest release is the tag it holds, which
// is "" for a release it does not have, and counts the requests it gets.
func githubLatest(t testing.TB, tag *atomic.Value, requests *atomic.Int32) release.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if tag.Load() == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, `{"tag_name": %q, "html_url": "https://example.test/%s"}`, tag.Load(), tag.Load())
	}))
	t.Cleanup(srv.Close)
	return release.Client{API: srv.URL, Web: srv.URL}
}

var _ = ginkgo.Describe("Server release checks", func() {
	ginkgo.It("report newer releases", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		var tag atomic.Value
		var requests atomic.Int32
		tag.Store("v0.4.0")
		var events []UpdateInfo
		c := NewUpdateChecker(githubLatest(t, &tag, &requests), func(info UpdateInfo) { events = append(events, info) })

		Expect(c.Check(ctx)).To(Succeed())
		if got := c.Info(); got.Available || got.Latest != "v0.4.0" || got.Version != "v0.4.0" {
			ginkgo.Fail(fmt.Sprintf("running the latest release: %+v", got))
		}

		tag.Store("v0.5.0")
		Expect(c.Check(ctx)).To(Succeed())
		want := UpdateInfo{Version: "v0.4.0", Latest: "v0.5.0", URL: "https://example.test/v0.5.0", Available: true}
		Expect(c.Info()).To(Equal(want))

		Expect(c.Check(ctx)).To(Succeed())
		tag.Store("")
		Expect(c.Check(ctx)).To(HaveOccurred(), "a release without a version was read")
		Expect(c.Info()).To(Equal(want))
		Expect(events).To(HaveLen(2))
		Expect(events[0].Available).To(BeFalse())
		Expect(events[1]).To(Equal(want))
	})

	ginkgo.It("skip development builds", func() {
		t := ginkgo.GinkgoTB()
		var tag atomic.Value
		var requests atomic.Int32
		tag.Store("v9.0.0")
		var notified atomic.Bool
		c := NewUpdateChecker(githubLatest(t, &tag, &requests), func(UpdateInfo) { notified.Store(true) })
		c.Start()
		c.Stop()
		Expect(notified.Load()).To(BeFalse())
		Expect(requests.Load()).To(BeNumerically("==", 0))
		Expect(c.Info().Available).To(BeFalse())
	})

	ginkgo.It("run when a release server starts", func() {
		t := ginkgo.GinkgoTB()
		releaseBuild(t, "0.4.0")
		var tag atomic.Value
		var requests atomic.Int32
		tag.Store("v0.5.0")
		found := make(chan UpdateInfo, 1)
		c := NewUpdateChecker(githubLatest(t, &tag, &requests), func(info UpdateInfo) { found <- info })
		c.Start()
		defer c.Stop()
		select {
		case got := <-found:
			Expect(got.Available).To(BeTrue())
			Expect(got.Latest).To(Equal("v0.5.0"))
		case <-time.After(5 * time.Second):
			ginkgo.Fail("no update report after startup")
		}
	})
})
