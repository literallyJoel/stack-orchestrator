package release

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// githubStub serves a release the way GitHub does: the latest release by API,
// and assets under /<repo>/releases/download/<tag>/.
func githubStub(t testing.TB, latest string, assets map[string]string) Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, latest)
	})
	mux.HandleFunc("/"+Repo+"/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		body, ok := assets[strings.TrimPrefix(r.URL.Path, "/"+Repo+"/releases/download/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return Client{API: srv.URL, Web: srv.URL}
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

var _ = ginkgo.Describe("Release downloads", func() {
	ginkgo.It("read the latest tag and release page", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := githubStub(t, `{"tag_name": "v0.4.0", "html_url": "https://github.com/o/r/releases/tag/v0.4.0"}`, nil)
		got, err := c.Latest(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal((Release{Tag: "v0.4.0", Version: "0.4.0", URL: "https://github.com/o/r/releases/tag/v0.4.0"})))
	})

	ginkgo.It("reject tags outside the stable app release channel", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		for _, tag := range []string{"plugins", "plugin-ssh/v1.0.0", "1.0.0", "v1.0.0-rc.1", "v1.0.0+dev"} {
			c := githubStub(t, fmt.Sprintf(`{"tag_name": %q}`, tag), nil)
			Expect(c.Latest(ctx)).Error().To(HaveOccurred(), "accepted %s", tag)
		}
	})

	ginkgo.It("read the desktop API from the release file", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		c := githubStub(t, "", map[string]string{
			"v0.4.0/desktop-api.txt": "0.4.0 0.1.5\n",
			"v0.3.0/desktop-api.txt": "0.3.0",
			"v0.2.0/desktop-api.txt": "0.1.0 0.1.5",
			"v0.1.0/desktop-api.txt": "0.1.0 broken",
		})
		Expect(c.DesktopAPI(ctx, "v0.4.0")).To(Equal("0.1.5"))
		Expect(c.DesktopAPI(ctx, "v0.3.0")).Error().To(HaveOccurred(), "accepted a file without a desktop API")
		Expect(c.DesktopAPI(ctx, "v0.2.0")).Error().To(HaveOccurred(), "accepted another release's contract")
		Expect(c.DesktopAPI(ctx, "v0.1.0")).Error().To(HaveOccurred(), "accepted a malformed desktop API")
		Expect(c.DesktopAPI(ctx, "v9.9.9")).Error().To(HaveOccurred(), "read a release that does not exist")
	})

	ginkgo.It("verify assets against published checksums", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		// sha256sum lists the files it was given, so names can start with ./
		sums := fmt.Sprintf("%s  ./good.tar.gz\n%s  ./bad.tar.gz\n%s  ./missing.tar.gz\n", sum("good"), sum("something else"), sum("gone"))
		c := githubStub(t, "", map[string]string{
			"v1.0.0/SHA256SUMS": sums, "v1.0.0/good.tar.gz": "good", "v1.0.0/bad.tar.gz": "bad", "v1.0.0/unlisted.tar.gz": "x",
		})
		dir := t.TempDir()

		path, err := c.Download(ctx, "v1.0.0", "good.tar.gz", dir)
		Expect(err).NotTo(HaveOccurred())
		if data, _ := os.ReadFile(path); string(data) != "good" || filepath.Dir(path) != dir {
			ginkgo.Fail(fmt.Sprintf("saved %q at %s", data, path))
		}

		for asset, want := range map[string]string{
			"bad.tar.gz":      "checksum",
			"unlisted.tar.gz": "no checksum",
			"missing.tar.gz":  "404",
		} {
			before, _ := os.ReadDir(dir)
			if _, err := c.Download(ctx, "v1.0.0", asset, dir); err == nil || !strings.Contains(err.Error(), want) {
				ginkgo.Fail(fmt.Sprintf("%s: error = %v, want one about %q", asset, err, want))
			}
			if after, _ := os.ReadDir(dir); len(after) != len(before) {
				ginkgo.Fail(fmt.Sprintf("%s: left a file behind", asset))
			}
		}
	})

	ginkgo.It("compare versions semantically", func() {
		for _, c := range []struct {
			a, b string
			want bool
		}{
			{"0.10.0", "0.9.0", true},
			{"v1.0.0", "1.0.0", false},
			{"1.0.0", "1.0.1", false},
			{"2.0.0-rc.1", "1.9.9", true},
		} {
			Expect(Newer(c.a, c.b)).To(Equal(c.want))
		}
		Expect(Newer("1.0.0", "dev")).Error().To(HaveOccurred(), "compared a version with a development build's name")
	})
})
