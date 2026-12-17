package release

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Release notes", func() {
	ginkgo.It("select a component and a stable version range", func(ctx ginkgo.SpecContext) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer ginkgo.GinkgoRecover()

			Expect(r.URL.Path).To(Equal("/repos/" + Repo + "/releases"))
			Expect(r.URL.Query().Get("page")).To(Equal("1"))
			_, _ = fmt.Fprint(w, `[
			{"tag_name":"v1.2.0"}, {"tag_name":"v1.3.0","body":"fixed"},
			{"tag_name":"plugin-ssh/v1.4.0","body":"ssh"}, {"tag_name":"plugin-ssh2/v1.5.0"},
			{"tag_name":"v1.10.0","published_at":"2026-12-14T10:00:00Z","body":"new"},
			{"tag_name":"v1.11.0"}, {"tag_name":"v1.6.0","draft":true},
			{"tag_name":"v1.7.0","prerelease":true}, {"tag_name":"v1.8.0-rc.1"},
			{"tag_name":"1.9.0"}, {"tag_name":"plugins"}, {"tag_name":"vbad"}
		]`)
		}))
		defer s.Close()
		c := Client{API: s.URL, Web: s.URL}
		notes, err := c.Notes(ctx, "", "v1.2.0", "v1.10.0")
		want := []Note{
			{Version: "1.10.0", Date: "2026-12-14", URL: c.PageURL("v1.10.0"), Body: "new"},
			{Version: "1.3.0", URL: c.PageURL("v1.3.0"), Body: "fixed"},
		}
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(notes, want)).To(BeTrue())
		notes, err = c.Notes(ctx, "ssh", "1.2.0", "1.10.0")
		Expect(err).NotTo(HaveOccurred())
		Expect(slices.Equal(notes, []Note{{Version: "1.4.0", URL: c.PageURL("plugin-ssh/v1.4.0"), Body: "ssh"}})).To(BeTrue())
	})

	ginkgo.It("continue past pages containing only other components", func(ctx ginkgo.SpecContext) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("page") {
			case "1":
				_ = json.NewEncoder(w).Encode(make([]publishedRelease, pageSize))
			case "2":
				_, _ = fmt.Fprint(w, `[{"tag_name":"v1.1.0"}]`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer s.Close()
		c := Client{API: s.URL}
		notes, err := c.Notes(ctx, "", "1.0.0", "1.1.0")
		Expect(err).NotTo(HaveOccurred())
		Expect(notes).To(HaveLen(1))
		Expect(notes[0].Version).To(Equal("1.1.0"))
	})
})
