package attention

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) *time.Time { t := now.Add(-d); return &t }

func ids(items []Item) []string {
	out := []string{}
	for _, i := range items {
		out = append(out, i.ID)
	}
	return out
}

func find(t testing.TB, items []Item, id string) Item {
	t.Helper()
	for _, i := range items {
		if i.ID == id {
			return i
		}
	}
	ginkgo.Fail(fmt.Sprintf("no %q in %v", id, ids(items)))
	return Item{}
}

var _ = ginkgo.Describe("Attention items", func() {
	ginkgo.It("stay empty for a healthy stack", func() {
		got := Evaluate(Input{
			Now: now, StackRunning: true, HostOK: true, Host: stats.Host{DiskUsedBytes: 50, DiskTotalBytes: 100},
			States: []stats.ContainerState{
				{Service: "web", Container: "web-1", State: "running", Health: stats.HealthHealthy, StartedAt: ago(time.Hour)},
				{Service: "migrate", Container: "migrate-1", State: "exited", ExitCode: 0},
			},
			Expected: []string{"web", "migrate"},
			Jobs:     []jobs.Info{{ID: "job-1", Title: "up", Status: jobs.Succeeded, EndedAt: *ago(time.Hour)}},
		})
		Expect(got).NotTo(BeNil())
		Expect(got).To(BeEmpty())
	})

	ginkgo.It("identify unhealthy, restarting, failed and missing containers", func() {
		t := ginkgo.GinkgoTB()
		got := Evaluate(Input{Now: now, StackRunning: true, Expected: []string{"web", "worker", "db", "ghost", "cron", "proxy"}, States: []stats.ContainerState{
			{Service: "web", Container: "web-1", State: "running", Health: stats.HealthUnhealthy, StartedAt: ago(time.Hour)},
			{Service: "worker", Container: "worker-1", State: "running", Restarts: 4, StartedAt: ago(2 * time.Minute), LastRestartAt: ago(2 * time.Minute)},
			{Service: "db", Container: "db-1", State: "exited", ExitCode: 137, OOMKilled: true},
			{Service: "cron", Container: "cron-1", State: "exited", ExitCode: 2},
			{Service: "proxy", Container: "proxy-1", State: "running", Health: stats.HealthStarting, StartedAt: ago(20 * time.Minute)},
		}})
		for id, severity := range map[string]string{
			"unhealthy:web-1": Critical, "restart-loop:worker-1": Critical, "oom:db-1": Critical,
			"exited:cron-1": Critical, "not-running:ghost": Warning, "starting:proxy-1": Warning,
		} {
			if it := find(t, got, id); it.Severity != severity || it.Message == "" {
				ginkgo.Fail(fmt.Sprintf("%s = %+v, want %s", id, it, severity))
			}
		}
		Expect(find(t, got, "oom:db-1").Message).To(ContainSubstring("memory"))
		Expect(ids(got)).NotTo(ContainElement("exited:db-1"), "an OOM kill was also reported as a plain exit")
		// Most severe first.
		seenWarning := false
		for _, it := range got {
			if it.Severity == Warning {
				seenWarning = true
			} else if seenWarning && it.Severity == Critical {
				ginkgo.Fail(fmt.Sprintf("a critical item follows a warning: %v", ids(got)))
			}
		}
		Expect(find(t, got, "unhealthy:web-1").Target).To(Equal((Target{Kind: TargetService, ID: "web"})))
	})

	ginkgo.It("ignore missing services when a stack is stopped", func() {
		Expect(Evaluate(Input{Now: now, Expected: []string{"web", "db"}})).To(BeEmpty())
		// A restarted container that has settled is not a loop.
		settled := Evaluate(Input{Now: now, States: []stats.ContainerState{{Service: "web", Container: "web-1", State: "running", Restarts: 5, StartedAt: ago(3 * time.Hour)}}})
		Expect(settled).To(BeEmpty())
	})

	ginkgo.It("report disk pressure", func() {
		t := ginkgo.GinkgoTB()
		check := func(used uint64) []Item {
			return Evaluate(Input{Now: now, HostOK: true, Host: stats.Host{DiskUsedBytes: used, DiskTotalBytes: 100}})
		}
		Expect(check(89)).To(BeEmpty())
		if it := find(t, check(90), "disk"); it.Severity != Warning || it.Target.Kind != TargetHost {
			ginkgo.Fail(fmt.Sprintf("90%%: %+v", it))
		}
		if it := find(t, check(96), "disk"); it.Severity != Critical || !strings.Contains(it.Message, "96%") {
			ginkgo.Fail(fmt.Sprintf("96%%: %+v", it))
		}
		big := &stats.DiskUsage{ReclaimableBytes: DockerReclaimableWarnBytes}
		if it := find(t, Evaluate(Input{Now: now, Disk: big}), "docker-space"); it.Severity != Warning || !strings.Contains(it.Message, "20.0 GB") {
			ginkgo.Fail(fmt.Sprintf("docker space: %+v", it))
		}
		Expect(Evaluate(Input{Now: now, Disk: &stats.DiskUsage{ReclaimableBytes: DockerReclaimableWarnBytes - 1}})).To(BeEmpty())
	})

	ginkgo.It("identify failed jobs", func() {
		t := ginkgo.GinkgoTB()
		failed := func(title string, ended time.Duration) []jobs.Info {
			return []jobs.Info{
				{ID: "job-1", Title: "earlier", Status: jobs.Succeeded, EndedAt: *ago(10 * time.Hour)},
				{ID: "job-2", Title: title, Status: jobs.Failed, EndedAt: *ago(ended)},
				{ID: "job-3", Title: "logs web", Status: jobs.Cancelled, EndedAt: *ago(time.Minute)},
				{ID: "job-4", Title: "still", Status: jobs.Running},
			}
		}
		if it := find(t, Evaluate(Input{Now: now, Jobs: failed("build", time.Hour)}), "job-failed:job-2"); it.Severity != Warning || it.Target != (Target{Kind: TargetJob, ID: "job-2"}) {
			ginkgo.Fail(fmt.Sprintf("job: %+v", it))
		}
		if it := find(t, Evaluate(Input{Now: now, Jobs: failed("roll out dev to main", time.Hour)}), "deploy-failed:job-2"); it.Severity != Critical {
			ginkgo.Fail(fmt.Sprintf("deploy: %+v", it))
		}
		Expect(Evaluate(Input{Now: now, Jobs: failed("build", 30*time.Hour)})).To(BeEmpty())
		// A later success clears it.
		later := append(failed("build", 2*time.Hour), jobs.Info{ID: "job-5", Title: "up", Status: jobs.Succeeded, EndedAt: *ago(time.Hour)})
		Expect(Evaluate(Input{Now: now, Jobs: later})).To(BeEmpty())
	})

	ginkgo.It("report endpoint and certificate problems", func() {
		t := ginkgo.GinkgoTB()
		down := func(failures int) endpoints.Status {
			return endpoints.Status{Endpoint: endpoints.Endpoint{ID: "e1", Name: "web :8080"}, Checked: true, Up: false, Error: "connection refused", ConsecutiveFailures: failures}
		}
		Expect(Evaluate(Input{Now: now, StackRunning: true, Endpoints: []endpoints.Status{down(1)}})).To(BeEmpty())
		it := find(t, Evaluate(Input{Now: now, StackRunning: true, Endpoints: []endpoints.Status{down(2)}}), "endpoint-down:e1")
		Expect(it.Severity).To(Equal(Critical))
		Expect(it.Message).To(ContainSubstring("connection refused"))
		Expect(it.Target).To(Equal((Target{Kind: TargetEndpoint, ID: "e1"})))
		Expect(Evaluate(Input{Now: now, StackRunning: false, Endpoints: []endpoints.Status{down(5)}})).To(BeEmpty())

		cert := func(left time.Duration) endpoints.Status {
			exp := now.Add(left)
			return endpoints.Status{Endpoint: endpoints.Endpoint{ID: "e2", Name: "api"}, Checked: true, Up: true, CertExpiresAt: &exp}
		}
		for left, want := range map[time.Duration]string{-time.Hour: Critical, 2 * 24 * time.Hour: Critical, 10 * 24 * time.Hour: Warning, 20 * 24 * time.Hour: ""} {
			got := Evaluate(Input{Now: now, StackRunning: true, Endpoints: []endpoints.Status{cert(left)}})
			if want == "" {
				Expect(got).To(BeEmpty())
				continue
			}
			if it := find(t, got, "cert:e2"); it.Severity != want {
				ginkgo.Fail(fmt.Sprintf("%v left: %+v, want %s", left, it, want))
			}
		}
	})

	ginkgo.It("flag an unreachable Docker daemon", func() {
		t := ginkgo.GinkgoTB()
		it := find(t, Evaluate(Input{Now: now, DockerError: "docker ps: cannot connect"}), "docker-unreachable")
		Expect(it.Severity).To(Equal(Critical))
		Expect(it.Message).NotTo(ContainSubstring("cannot connect"))
	})
})
