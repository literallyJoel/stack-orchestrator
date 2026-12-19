//go:build integration

package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Upstream log pipeline", ginkgo.Label("docker"), func() {
	ginkgo.It("collects only selected services, searches structured fields and preserves data across restarts", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoT()
		id := fmt.Sprintf("so-log-test-%d", time.Now().UnixNano())
		p := project{t.TempDir(), settings{RetentionDays: 1, DiskGiB: 1, Projects: []string{id}, Exclude: []string{"other"}}}
		ginkgo.DeferCleanup(func() {
			_, err := p.run(context.Background(), "down", "--timeout", "2", "--volumes")
			Expect(err).NotTo(HaveOccurred())
		})
		endpoint, err := p.start(ctx)
		if err != nil {
			logs, _ := p.run(ctx, "logs", "--no-color")
			ginkgo.Fail(err.Error() + "\n" + logs)
		}
		Expect(p.running(ctx)).To(BeTrue())
		db, err := newVictoria(endpoint, "")
		Expect(err).NotTo(HaveOccurred())
		_, err = p.run(ctx, "exec", "-T", "collector", "vector", "validate", "--skip-healthchecks", "/etc/vector/vector.json")
		if err != nil {
			logs, _ := p.run(ctx, "logs", "collector")
			ginkgo.Fail(logs)
		}
		for _, fixture := range []struct{ project, service string }{{id + "-other", "api"}, {id, "other"}, {id, "api"}} {
			out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--network=none", "--label", "com.docker.compose.project="+fixture.project, "--label", "com.docker.compose.service="+fixture.service, "alpine:3.23", "sh", "-c", `sleep 2; echo '{"level":"ERROR","message":"request failed","trace_id":"abc"}'; echo 'password=hunter2'; sleep 60`).Output()
			Expect(err).NotTo(HaveOccurred())
			cid := strings.TrimSpace(string(out))
			ginkgo.DeferCleanup(func() { Expect(exec.Command("docker", "rm", "-f", cid).Run()).To(Succeed()) })
		}
		w := window{project: id, start: time.Now().Add(-time.Minute), step: time.Second}
		query := func() ([]Entry, error) {
			w.End = time.Now()
			rows, _, err := db.search(ctx, w)
			return rows, err
		}
		Eventually(query, 40*time.Second, 500*time.Millisecond).Should(HaveLen(2), func() string { logs, _ := p.run(ctx, "logs", "collector"); return logs })
		rows, err := query()
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(ContainElement(HaveField("Message", "[redacted]")))
		Expect(rows).To(HaveEach(HaveField("Service", "api")))
		// Check the raw store before the adapter's second redaction pass.
		raw, err := db.read(ctx, "query", w, url.Values{})
		Expect(err).NotTo(HaveOccurred())
		stored, err := io.ReadAll(raw)
		Expect(raw.Close()).To(Succeed())
		Expect(err).NotTo(HaveOccurred())
		Expect(string(stored)).To(ContainSubstring("[redacted]"))
		Expect(string(stored)).NotTo(ContainSubstring("hunter2"))
		other := w
		other.project += "-other"
		outside, _, err := db.search(ctx, other)
		Expect(err).NotTo(HaveOccurred())
		Expect(outside).To(BeEmpty())

		w.Text = "Request failed"
		w.Field, w.Value = "trace_id", "abc"
		w.Services = []string{"api", "worker"}
		w.Level = "error"
		rows, err = query()
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].Fields).To(HaveKeyWithValue("trace_id", "abc"))
		buckets, err := db.volume(ctx, w)
		Expect(err).NotTo(HaveOccurred())
		Expect(buckets).To(ContainElement(HaveField("Errors", int64(1))))
		w.Text = `") OR * | stats count() #`
		rows, err = query()
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(BeEmpty())
		w.Text = "Request failed"
		Expect(p.stop()).To(Succeed())
		Expect(p.running(ctx)).To(BeFalse())
		// Finder can start the plugin without Docker on its inherited PATH.
		t.Setenv("PATH", t.TempDir())
		endpoint, err = p.start(ctx)
		Expect(err).NotTo(HaveOccurred())
		db, err = newVictoria(endpoint, "")
		Expect(err).NotTo(HaveOccurred())
		Eventually(query, 15*time.Second, 500*time.Millisecond).Should(HaveLen(1))
	}, ginkgo.SpecTimeout(5*time.Minute))
})
