package endpoints

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func clock() func() time.Time { return time.Now }

var _ = ginkgo.Describe("Endpoint monitoring", func() {
	ginkgo.It("discovers published ports and Traefik routers", func() {
		services := []compose.Service{
			{Name: "web", Ports: []compose.Port{{Published: 8080, Target: 80, Protocol: "tcp"}, {HostIP: "127.0.0.1", Published: 8443, Target: 443, Protocol: "tcp"}, {Published: 5353, Target: 53, Protocol: "udp"}}},
			{Name: "db", Ports: []compose.Port{{Published: 5432, Target: 5432, Protocol: "tcp"}}},
			{Name: "api", Labels: map[string]string{
				"traefik.enable":                "true",
				"traefik.http.routers.api.rule": "Host(`api.example.com`) && PathPrefix(`/v1`)",
				"traefik.http.routers.api.tls":  "true",
				"traefik.http.routers.app.rule": "Host(`app.example.com`, `www.example.com`)",
				"traefik.http.routers.re.rule":  "HostRegexp(`{sub:.+}.example.com`)",
				"secret.token":                  "hunter2",
			}},
		}
		got := Discover(services, nil, false)
		urls := map[string]Endpoint{}
		for _, e := range got {
			urls[e.URL] = e
		}
		for _, want := range []string{
			"http://127.0.0.1:8080/", "https://127.0.0.1:8443/",
			"https://api.example.com/v1", "http://app.example.com/", "http://www.example.com/",
		} {
			if _, ok := urls[want]; !ok {
				ginkgo.Fail(fmt.Sprintf("missing %s in %v", want, got))
			}
		}
		for _, e := range got {
			Expect(e.URL).NotTo(ContainSubstring(":5432"))
			Expect(e.URL).NotTo(ContainSubstring(":5353"))
			Expect(e.URL).NotTo(ContainSubstring("{"))
			Expect(e.Name + e.URL + e.ID).NotTo(ContainSubstring("hunter2"))
		}
		Expect(urls["https://api.example.com/v1"].Source).To(Equal(SourceTraefik))
		Expect(urls["http://127.0.0.1:8080/"].Source).To(Equal(SourcePort))
	})

	ginkgo.It("merges configured endpoints", func() {
		services := []compose.Service{{Name: "web", Ports: []compose.Port{{Published: 8080, Target: 80, Protocol: "tcp"}}}}
		configured := []Configured{
			{URL: "http://127.0.0.1:8080/", Name: "Front", ExpectedStatus: 204},
			{URL: "https://status.example.com/health"},
		}
		got := Discover(services, configured, false)
		Expect(got).To(HaveLen(2))
		Expect(got[0].Name).To(Equal("Front"))
		Expect(got[0].ExpectedStatus).To(BeNumerically("==", 204))
		Expect(got[0].Source).To(Equal(SourcePort))
		Expect(got[1].Source).To(Equal(SourceConfig))
		Expect(got[1].Name).To(Equal("status.example.com/health"))
		if only := Discover(services, configured, true); len(only) != 2 || only[0].Source != SourceConfig {
			ginkgo.Fail(fmt.Sprintf("with discovery off: %+v", only))
		}
		var many []Configured
		for i := range 40 {
			many = append(many, Configured{URL: "http://h" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".test/"})
		}
		Expect(Discover(nil, many, true)).To(HaveLen(MaxEndpoints))
	})

	ginkgo.It("rejects URLs that probes cannot safely use", func() {
		for _, ok := range []string{"http://localhost:8080/", "https://example.com/health?x=1"} {
			Expect(ValidURL(ok)).To(Succeed())
		}
		for _, bad := range []string{"", "ftp://example.com", "file:///etc/passwd", "http://", "http://user:pw@example.com/", "https://example.com/#frag", "example.com", "gopher://x"} {
			Expect(ValidURL(bad)).NotTo(BeNil())
		}
	})

	ginkgo.It("records status and latency without sending credentials", func(ctx ginkgo.SpecContext) {
		var header http.Header
		var method string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header, method = r.Header.Clone(), r.Method
			time.Sleep(20 * time.Millisecond)
			w.WriteHeader(http.StatusTeapot)
		}))
		defer srv.Close()
		res := Probe(ctx, NewClient(), Endpoint{URL: srv.URL}, clock())
		Expect(res.StatusCode).To(Equal(http.StatusTeapot))
		Expect(res.Err).To(Equal(""))
		Expect(res.Latency).To(BeNumerically(">=", 20*time.Millisecond))
		Expect(method).To(Equal(http.MethodGet))
		for _, h := range []string{"Authorization", "Cookie", "Proxy-Authorization", "X-Api-Key"} {
			Expect(header.Get(h)).To(Equal(""))
		}
		Expect(res.Up(0)).To(BeTrue())
		Expect(res.Up(200)).To(BeFalse())
		Expect(res.Up(418)).To(BeTrue())
		Expect((Result{StatusCode: 503}).Up(0)).To(BeFalse(), "a 503 counts as up")
	})

	ginkgo.It("stops on redirects to a different host", func(ctx ginkgo.SpecContext) {
		var hits atomic.Int32
		other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
		defer other.Close()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/away":
				// 127.0.0.1 against localhost: a different host.
				http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
			case "/same":
				http.Redirect(w, r, "/final", http.StatusFound)
			default:
				w.WriteHeader(http.StatusOK)
			}
		}))
		defer srv.Close()
		away := Probe(ctx, NewClient(), Endpoint{URL: srv.URL + "/away"}, clock())
		Expect(away.StatusCode).To(Equal(http.StatusFound))
		Expect(hits.Load()).To(BeNumerically("==", 0))
		same := Probe(ctx, NewClient(), Endpoint{URL: srv.URL + "/same"}, clock())
		Expect(same.StatusCode).To(Equal(http.StatusOK))
	})

	ginkgo.It("describes a failure without exposing the URL", func(ctx ginkgo.SpecContext) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		res := Probe(ctx, NewClient(), Endpoint{URL: url + "/secret-path"}, clock())
		Expect(res.Err).To(Equal("connection refused"))
		Expect(res.StatusCode).To(BeNumerically("==", 0))
		Expect(res.Up(0)).To(BeFalse())
		Expect(res.Err).NotTo(ContainSubstring("secret-path"))
		Expect(res.Err).NotTo(ContainSubstring("127.0.0.1"))
		if bad := Probe(ctx, NewClient(), Endpoint{URL: "://"}, clock()); bad.Err == "" {
			ginkgo.Fail("an invalid URL gave no error")
		}
	})

	ginkgo.It("times out unresponsive probes", func(specCtx ginkgo.SpecContext) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
		defer srv.Close()
		defer close(release)
		ctx, cancel := specCtx, func() {}
		defer cancel()
		client := NewClient()
		client.Timeout = 50 * time.Millisecond
		if res := Probe(ctx, client, Endpoint{URL: srv.URL}, clock()); res.Err != "timed out" {
			ginkgo.Fail(fmt.Sprintf("res = %+v", res))
		}
	})

	ginkgo.It("reads an untrusted certificate", func(ctx ginkgo.SpecContext) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
		defer srv.Close()
		res := Probe(ctx, NewClient(), Endpoint{URL: srv.URL}, clock())
		Expect(res.Err).To(Equal(""))
		Expect(res.StatusCode).To(BeNumerically("==", 200))
		Expect(res.CertNotAfter).NotTo(BeNil())
		Expect(res.CertNotAfter.Equal(srv.Certificate().NotAfter)).To(BeTrue())
	})

	ginkgo.It("retains uptime and history across refreshes", func() {
		tr := new(Tracker)
		web := Endpoint{ID: "port:web:80", Name: "web", URL: "http://x/"}
		tr.Set([]Endpoint{web, {ID: "gone", URL: "http://gone/"}})
		at := time.Now()
		for i, code := range []int{200, 200, 503, 503, 200} {
			tr.Record(web.ID, Result{At: at.Add(time.Duration(i) * time.Second), StatusCode: code, Latency: 5 * time.Millisecond})
		}
		tr.Record("unknown", Result{})
		tr.Set([]Endpoint{web})
		st := tr.Statuses()
		Expect(st).To(HaveLen(1))
		s := st[0]
		Expect(s.Checked).To(BeTrue())
		Expect(s.Up).To(BeTrue())
		Expect(s.Checks).To(BeNumerically("==", 5))
		Expect(*s.UptimePercent).To(BeNumerically("==", 60))
		Expect(s.ConsecutiveFailures).To(BeNumerically("==", 0))
		Expect(s.Since).NotTo(BeNil())
		Expect(s.Since.Equal(at.Add(4 * time.Second))).To(BeTrue())
		Expect(s.Recent).To(HaveLen(5))
		Expect(s.Recent[2].Up).To(BeFalse())
		tr.Record(web.ID, Result{At: at.Add(5 * time.Second), Err: "timed out"})
		tr.Record(web.ID, Result{At: at.Add(6 * time.Second), Err: "timed out"})
		if s := tr.Statuses()[0]; s.Up || s.ConsecutiveFailures != 2 || s.Error != "timed out" {
			ginkgo.Fail(fmt.Sprintf("after two failures: %+v", s))
		}
	})

	ginkgo.It("limits the number of retained checks", func() {
		tr := new(Tracker)
		tr.Set([]Endpoint{{ID: "a", URL: "http://a/"}})
		for i := range KeepChecks + 500 {
			tr.Record("a", Result{At: time.Unix(int64(i), 0), StatusCode: 200})
		}
		s := tr.Statuses()[0]
		Expect(s.Checks).To(Equal(KeepChecks))
		Expect(s.Recent).To(HaveLen(RecentChecks))
	})

	ginkgo.It("returns empty lists instead of null", func() {
		tr := new(Tracker)
		tr.Set([]Endpoint{{ID: "a", URL: "http://a/"}})
		s := tr.Statuses()[0]
		Expect(s.Recent).NotTo(BeNil())
		Expect(s.Checked).To(BeFalse())
		Expect(s.UptimePercent).To(BeNil())
	})

	// A URL a user configures may carry a token in its query. The dashboard gets
	// the endpoint's ID and status, never the query's values; the probe still
	// requests the whole URL.
	ginkgo.It("keeps tokens in configured URLs off the dashboard", func() {
		const raw = "https://example.com/health?token=s3cret&verbose"
		found := Discover(nil, []Configured{{URL: raw}}, false)
		Expect(found).To(HaveLen(1))
		Expect(found[0].URL).To(Equal(raw))
		tracker := new(Tracker)
		tracker.Set(found)
		tracker.Record(found[0].ID, Result{At: time.Now(), StatusCode: 200})
		statuses := tracker.Statuses()
		Expect(statuses).To(HaveLen(1))
		s := statuses[0]
		Expect(s.ID + s.Name + s.URL).NotTo(ContainSubstring("s3cret"))
		Expect(s.URL).To(Equal("https://example.com/health?token=…&verbose=…"))
		if again := Discover(nil, []Configured{{URL: raw}}, false); again[0].ID != s.ID {
			ginkgo.Fail(fmt.Sprintf("the ID changed across refreshes: %q, then %q", s.ID, again[0].ID))
		}
		Expect(Redact("http://127.0.0.1:8080/")).To(Equal("http://127.0.0.1:8080/"), "a URL without a query was changed")
	})

	ginkgo.It("recognises link-local, metadata and unspecified addresses", func() {
		for _, host := range []string{
			"169.254.169.254", "169.254.0.1", "fe80::1", "[fe80::1]", "fe80::1%eth0", "fd00:ec2::254", "100.100.100.200",
			"0.0.0.0", "::", "::ffff:169.254.169.254", "FE80::ABCD",
		} {
			Expect(ForbiddenAddress(host)).To(BeTrue())
		}
		for _, host := range []string{"127.0.0.1", "::1", "10.0.0.5", "192.168.1.9", "93.184.216.34", "example.com", "localhost", ""} {
			Expect(ForbiddenAddress(host)).To(BeFalse())
		}
		for _, name := range []string{"metadata.google.internal", "Metadata.Google.Internal.", "metadata.goog", "instance-data"} {
			Expect(ForbiddenName(name)).To(BeTrue())
		}
		Expect(ForbiddenName("api.example.com")).To(BeFalse(), "an ordinary name is forbidden")
	})

	ginkgo.It("filters unsafe discovered addresses while keeping configured endpoints", func() {
		svc := compose.Service{
			Name: "web",
			Ports: []compose.Port{
				{Target: 80, Published: 8080, Protocol: "tcp", HostIP: "169.254.169.254"},
				{Target: 80, Published: 8081, Protocol: "tcp", HostIP: "fe80::1"},
				{Target: 80, Published: 8082, Protocol: "tcp", HostIP: "0.0.0.0"},
				{Target: 80, Published: 8083, Protocol: "tcp"},
			},
			Labels: map[string]string{
				"traefik.http.routers.a.rule": "Host(`169.254.169.254`) || Host(`metadata.google.internal`) || Host(`0.0.0.0`) || Host(`app.example.com`)",
			},
		}
		got := Discover([]compose.Service{svc}, []Configured{{Name: "Metadata", URL: "http://169.254.169.254/latest/"}}, false)
		urls := map[string]Endpoint{}
		for _, e := range got {
			urls[e.URL] = e
		}
		for _, want := range []string{"http://127.0.0.1:8082/", "http://127.0.0.1:8083/", "http://app.example.com/"} {
			if e, ok := urls[want]; !ok || e.Trusted {
				ginkgo.Fail(fmt.Sprintf("%s: %+v, found %v", want, e, ok))
			}
		}
		Expect(got).To(HaveLen(4))
		if e, ok := urls["http://169.254.169.254/latest/"]; !ok || !e.Trusted || e.Source != SourceConfig {
			ginkgo.Fail(fmt.Sprintf("an endpoint the admin listed was dropped or distrusted: %+v", e))
		}
	})

	ginkgo.It("blocks probes to forbidden addresses only for discovered endpoints", func(ctx ginkgo.SpecContext) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
		defer srv.Close()

		// A literal address is refused before any connection.
		res := Probe(ctx, NewClient(), Endpoint{URL: "http://169.254.169.254/latest/meta-data/"}, clock())
		Expect(res.Err).To(Equal("address not allowed"))
		Expect(res.StatusCode).To(BeNumerically("==", 0))

		// A name that resolves to a forbidden address is refused too: localhost
		// resolves to the loopback, which is made forbidden for this test.
		forbiddenPrefixes = append(forbiddenPrefixes, netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"))
		defer func() { forbiddenPrefixes = forbiddenPrefixes[:len(forbiddenPrefixes)-2] }()
		_, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")
		byName := "http://localhost:" + port + "/"
		res = Probe(ctx, NewClient(), Endpoint{URL: byName, Source: SourceTraefik}, clock())
		Expect(res.Err).To(Equal("address not allowed"))
		Expect(hits.Load()).To(BeNumerically("==", 0))
		res = Probe(ctx, NewClient(), Endpoint{URL: byName, Source: SourceConfig, Trusted: true}, clock())
		Expect(res.Err).To(Equal(""))
		Expect(res.StatusCode).To(Equal(http.StatusOK))
		Expect(hits.Load()).To(BeNumerically("==", 1))
	})

	ginkgo.It("stops at redirects with credentials and sends no authorization", func(ctx ginkgo.SpecContext) {
		var final atomic.Int32
		var auth atomic.Value
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth.Store(r.Header.Get("Authorization"))
			switch r.URL.Path {
			case "/creds":
				http.Redirect(w, r, "http://user:pw@"+strings.TrimPrefix(srv.URL, "http://")+"/final", http.StatusFound)
			case "/final":
				final.Add(1)
			}
		}))
		defer srv.Close()
		res := Probe(ctx, NewClient(), Endpoint{URL: srv.URL + "/creds"}, clock())
		Expect(res.StatusCode).To(Equal(http.StatusFound))
		Expect(final.Load()).To(BeNumerically("==", 0))
		if got, _ := auth.Load().(string); got != "" {
			ginkgo.Fail(fmt.Sprintf("the probe sent Authorization %q", got))
		}
	})
})
