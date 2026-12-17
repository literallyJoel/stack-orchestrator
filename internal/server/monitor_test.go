package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// secret is planted in everything a dashboard must not show: the stack's
// compose hook, an overlay's environment, a job's output and error, and a
// container's environment as docker would print it.
const secret = "hunter2-s3cr3t"

// monitorDocker answers as docker does for a stack named dev, and records what it
// was asked.
type monitorDocker struct {
	mu      sync.Mutex
	ps      string
	inspect string
	stats   string
	df      string
	fail    error
	calls   [][]string
}

func (f *monitorDocker) run(_ context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if f.fail != nil {
		return "", f.fail
	}
	switch args[0] {
	case "ps":
		return f.ps, nil
	case "inspect":
		return f.inspect, nil
	case "stats":
		return f.stats, nil
	case "system":
		return f.df, nil
	}
	return "", errors.New("unexpected docker " + args[0])
}

func (f *monitorDocker) set(ps, inspect string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ps, f.inspect = ps, inspect
}

const (
	psHealthy = "dev\tweb\tdev-web-1\trunning\tUp 1 hour (healthy)\t0.0.0.0:8080->80/tcp\n" +
		"dev\tdb\tdev-db-1\trunning\tUp 1 hour\t5432/tcp\n" +
		"other\tapi\tother-api-1\trunning\tUp 1 hour\t\n"
	inspectHealthy = "/dev-web-1\t0\trunning\thealthy\t2026-01-01T10:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n" +
		"/dev-db-1\t0\trunning\tnone\t2026-01-01T10:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n"
	psSick = "dev\tweb\tdev-web-1\trunning\tUp 1 hour (unhealthy)\t0.0.0.0:8080->80/tcp\n" +
		"dev\tdb\tdev-db-1\texited\tExited (1) a second ago\t\n" +
		"other\tapi\tother-api-1\trunning\tUp 1 hour\t\n"
	inspectSick = "/dev-web-1\t2\trunning\tunhealthy\t2026-01-01T11:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n" +
		"/dev-db-1\t0\texited\tnone\t2026-01-01T10:00:00Z\t2026-01-01T11:00:00Z\t1\tfalse\n"
	statsOut = `{"Name":"dev-web-1","CPUPerc":"5.00%","MemUsage":"10MiB / 1GiB","NetIO":"1kB / 1kB"}` + "\n" +
		`{"Name":"dev-db-1","CPUPerc":"1.00%","MemUsage":"20MiB / 1GiB","NetIO":"0B / 0B"}` + "\n"
	dfOut = `{"Active":"1","Reclaimable":"25GB (80%)","Size":"30GB","TotalCount":"5","Type":"Images"}` + "\n"
)

// monitored is a server with a workspace of one stack, dev, with a repo behind
// its web service, and a monitor that asks the fake docker.
func monitored(t testing.TB) (*Server, *monitorDocker, *clockT) {
	t.Helper()
	srv := New(shortDir(t), nil)
	root := t.TempDir()
	Expect(config.WriteWorkspace(srv.Deps.AppDir, root)).To(Succeed())
	Expect(config.UpdateSettings(root, func(set *config.Settings) error {
		set.PutStack(config.Stack{
			ID: "dev", Name: "Dev", ProjectName: "dev", ComposeFiles: []string{root + "/compose.yml"},
			ComposeHook: "echo " + secret, ServiceRepos: map[string][]string{"web": {"api"}},
		})
		set.PutStack(config.Stack{ID: "other", Name: "Other", ProjectName: "other", ComposeFiles: []string{root + "/o.yml"}})
		set.ActiveStackID = "dev"
		return nil
	})).To(Succeed())
	fake := &monitorDocker{stats: statsOut, df: dfOut}
	fake.set(psHealthy, inspectHealthy)
	clock := &clockT{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	srv.Deps.monitor.docker = fake.run
	srv.Deps.monitor.now = clock.now
	// The machine's own disk must not decide what the tests expect.
	srv.Deps.monitor.hostUsage = func(context.Context, string) (stats.Host, error) {
		return stats.Host{CPUPercent: 12, MemoryUsedBytes: 4, MemoryTotalBytes: 8, DiskUsedBytes: 10, DiskTotalBytes: 100}, nil
	}
	return srv, fake, clock
}

type clockT struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clockT) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clockT) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func describeMonitor(suite *testing.T) {
	ginkgo.Describe("Dashboard monitoring", func() {
		ginkgo.It("retains only host history without an active stack", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, _, clock := monitored(t)
			d := srv.Deps
			d.monitor.sample(ctx)
			Expect((&SettingsService{d: d}).DeleteStack("dev")).To(Succeed())
			svc := &StatsService{d: d}
			if stacks := svc.StacksOverview(); len(stacks) != 1 || stacks[0].ID != "other" || stacks[0].Active {
				ginkgo.Fail(fmt.Sprintf("overview before the next Docker sample = %+v", stacks))
			}
			clock.advance(HistoryInterval)
			d.monitor.sample(ctx)
			snapshot, err := svc.Snapshot(ctx, "")
			Expect(err).NotTo(HaveOccurred())
			Expect(snapshot.StackID).To(Equal(""))
			Expect(snapshot.Containers).NotTo(BeNil())
			Expect(len(snapshot.Containers)).To(BeNumerically("<=", 0))
			if health, err := svc.Health(""); err != nil || health == nil || len(health) != 0 {
				ginkgo.Fail(fmt.Sprintf("health without a stack = %+v, %v", health, err))
			}
			history, err := svc.History("", 600)
			Expect(err).NotTo(HaveOccurred())
			Expect(history.StackID).To(Equal(""))
			Expect(history.Host.CPUPercent).To(HaveLen(2))
			Expect(history.Containers).To(BeEmpty())
		})

		ginkgo.It("updates history, health, overview and attention from one sample", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, fake, clock := monitored(t)
			d := srv.Deps
			svc := &StatsService{d: d}
			d.monitor.sample(ctx)
			clock.advance(HistoryInterval)
			d.monitor.sample(ctx)

			series, err := svc.History("", 600)
			Expect(err).NotTo(HaveOccurred())
			Expect(series.StackID).To(Equal("dev"))
			Expect(series.Times).To(HaveLen(2))
			Expect(series.Containers).To(HaveLen(2))
			Expect(series.Host.CPUPercent).To(HaveLen(2))
			Expect(series.Containers[0].Service).To(Equal("db"))
			Expect(*series.Containers[1].CPUPercent[1]).To(BeNumerically("==", 5))
			Expect(svc.History("nope", 0)).Error().To(HaveOccurred(), "an unknown stack has a history")

			health, err := svc.Health("")
			Expect(err).NotTo(HaveOccurred())
			Expect(health).To(HaveLen(2))
			Expect(health[0].Health).To(Equal(stats.HealthHealthy))
			other, _ := svc.Health("other")
			Expect(other).To(HaveLen(1))
			Expect(other[0].Container).To(Equal("other-api-1"))
			Expect(other[0].StartedAt).To(BeNil())

			overview := svc.StacksOverview()
			Expect(overview).To(HaveLen(2))
			Expect(overview[0].Active).To(BeTrue())
			Expect(overview[0].Running).To(BeNumerically("==", 2))
			Expect(overview[0].Total).To(BeNumerically("==", 2))
			Expect(overview[0].Unhealthy).To(BeNumerically("==", 0))
			Expect(overview[1].Active).To(BeFalse())
			Expect(overview[1].Running).To(BeNumerically("==", 1))
			Expect(svc.Attention()).To(BeEmpty())

			// The stack gets sick: the web service is unhealthy and restarted, the db exited.
			fake.set(psSick, inspectSick)
			clock.advance(HistoryInterval)
			d.monitor.sample(ctx)
			got := svc.Attention()
			ids := []string{}
			for _, it := range got {
				ids = append(ids, it.ID)
			}
			Expect(strings.Join(ids, ",")).To(Equal("exited:dev-db-1,unhealthy:dev-web-1"))
			if o := svc.StacksOverview()[0]; o.Unhealthy != 1 || o.Running != 1 {
				ginkgo.Fail(fmt.Sprintf("overview = %+v", o))
			}

			var kinds []string
			for _, it := range (&ActivityService{d: d}).Recent(10) {
				kinds = append(kinds, it.Kind)
			}
			for _, want := range []string{activity.ContainerRestarted, activity.ContainerUnhealthy, activity.ContainerExited} {
				Expect(contains(kinds, want)).To(BeTrue())
			}
		})

		ginkgo.It("reports Docker outages once and continues sampling the host", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, fake, clock := monitored(t)
			d := srv.Deps
			d.monitor.sample(ctx)
			fake.fail = errors.New("docker ps: Cannot connect to the Docker daemon")
			for range 3 {
				clock.advance(HistoryInterval)
				d.monitor.sample(ctx)
			}
			series, _ := (&StatsService{d: d}).History("", 600)
			Expect(series.Times).To(HaveLen(4))
			Expect(series.Host.CPUPercent[3]).NotTo(BeNil())
			att := (&StatsService{d: d}).Attention()
			Expect(att).To(HaveLen(1))
			Expect(att[0].Kind).To(Equal("docker-unreachable"))
			Expect(att[0].Message).NotTo(ContainSubstring("Cannot connect"))
			n := 0
			for _, it := range d.activity.Recent(50) {
				if it.Kind == activity.DockerUnreachable {
					n++
				}
			}
			Expect(n).To(BeNumerically("==", 1))
		})

		ginkgo.It("limits expensive disk measurements", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, fake, clock := monitored(t)
			d := srv.Deps
			svc := &StatsService{d: d}
			Expect(svc.DiskUsage()).To(BeNil(), "disk usage before any measurement")
			d.monitor.slow(ctx)
			got := svc.DiskUsage()
			Expect(got).NotTo(BeNil())
			Expect(got.ReclaimableBytes).To(BeNumerically("==", 25_000_000_000))
			// docker system df is expensive: not again within the interval.
			count := func() int {
				fake.mu.Lock()
				defer fake.mu.Unlock()
				n := 0
				for _, c := range fake.calls {
					if c[0] == "system" {
						n++
					}
				}
				return n
			}
			clock.advance(DiskInterval - time.Second)
			d.monitor.slow(ctx)
			Expect(count()).To(BeNumerically("==", 1))
			clock.advance(2 * time.Second)
			d.monitor.slow(ctx)
			Expect(count()).To(BeNumerically("==", 2))
			if att := svc.Attention(); len(att) != 1 || att[0].Kind != "docker-space" {
				ginkgo.Fail(fmt.Sprintf("attention = %+v", att))
			}
		})

		ginkgo.It("keeps a late disk sample from replacing the post-cleanup measurement", func() {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			m := srv.Deps.monitor
			svc := &StatsService{d: srv.Deps}
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				m.now = time.Now
				start := time.Now()
				m.docker = func(context.Context, ...string) (string, error) {
					if time.Now().Equal(start) {
						time.Sleep(2 * time.Second)
						return dfOut, nil
					}
					return strings.Replace(dfOut, "25GB", "1GB", 1), nil
				}
				go m.measureDisk(t.Context())
				time.Sleep(time.Second)
				m.measureDisk(t.Context())
				time.Sleep(time.Second)
				synctest.Wait()
				if got := svc.DiskUsage(); got == nil || got.ReclaimableBytes != 1_000_000_000 {
					ginkgo.Fail(fmt.Sprintf("disk usage after both measurements finished = %+v", got))
				}
			})
		})

		ginkgo.It("prunes unused Docker data and measures again", func() {
			t := ginkgo.GinkgoTB()
			srv, _, clock := monitored(t)
			t.Setenv("PRUNE_EXIT", "0")
			bin := t.TempDir()
			Expect(os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\necho \"pruned: $*\"\nexit \"$PRUNE_EXIT\"\n"), 0o700)).To(Succeed())
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			svc := &StatsService{d: srv.Deps}

			// Named volumes are never removed, and anonymous ones only when asked.
			for volumes, want := range map[bool]string{false: "pruned: system prune --all --force", true: "pruned: system prune --all --force --volumes"} {
				done := waitJob(t, srv.Deps, svc.PruneDocker(volumes), nil)
				out, _ := srv.Deps.Jobs.Output(done.ID)
				Expect(done.Status).To(Equal(jobs.Succeeded))
				Expect(out).To(ContainElement(want))
			}
			if got := svc.DiskUsage(); got == nil || got.ReclaimableBytes != 25_000_000_000 {
				ginkgo.Fail(fmt.Sprintf("disk usage after cleaning up = %+v", got))
			}

			// Docker may remove some resources before reporting an error.
			clock.advance(time.Second)
			t.Setenv("PRUNE_EXIT", "1")
			done := waitJob(t, srv.Deps, svc.PruneDocker(false), nil)
			if got := svc.DiskUsage(); done.Status != jobs.Failed || got == nil || !got.Time.Equal(clock.now()) {
				ginkgo.Fail(fmt.Sprintf("failed cleanup job %s left disk usage at %+v", done.Status, got))
			}
		})

		ginkgo.It("probes endpoints only while the stack runs", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, fake, _ := monitored(t)
			d := srv.Deps
			svc := &StatsService{d: d}
			var probed []string
			d.monitor.client = &endpointClient{probe: func(_ context.Context, ep endpoints.Endpoint) endpoints.Result {
				probed = append(probed, ep.URL)
				return endpoints.Result{At: d.monitor.now(), StatusCode: 502, Latency: time.Millisecond}
			}}
			root, _, err := d.settings()
			Expect(err).NotTo(HaveOccurred())
			Expect(config.UpdateSettings(root, func(set *config.Settings) error {
				stack, err := set.FindStack("dev")
				if err != nil {
					return err
				}
				stack.Endpoints = []config.Endpoint{{Name: "web", URL: "http://127.0.0.1:8080/"}}
				set.PutStack(stack)
				return nil
			})).To(Succeed())
			d.monitor.readServices = (&countingServices{}).read
			d.monitor.sample(ctx)
			d.monitor.refreshServices(ctx)

			fake.set("", "")
			d.monitor.sample(ctx)
			d.monitor.probe(ctx)
			Expect(probed).To(BeEmpty())
			fake.set(psHealthy, inspectHealthy)
			d.monitor.sample(ctx)
			d.monitor.probe(ctx)
			d.monitor.probe(ctx)
			Expect(probed).To(HaveLen(2))
			report, err := svc.Endpoints("")
			Expect(err).NotTo(HaveOccurred())
			Expect(report.Probing).To(BeTrue())
			Expect(report.Endpoints).To(HaveLen(1))
			Expect(report.Endpoints[0].Up).To(BeFalse())
			Expect(report.Endpoints[0].StatusCode).To(BeNumerically("==", 502))
			att := svc.Attention()
			Expect(att).To(HaveLen(1))
			Expect(att[0].ID).To(Equal("endpoint-down:" + report.Endpoints[0].ID))
			if other, _ := svc.Endpoints("other"); len(other.Endpoints) != 0 || other.Probing {
				ginkgo.Fail(fmt.Sprintf("another stack has endpoints: %+v", other))
			}
		})

		ginkgo.It("keeps late probes with their original workspace and stack", func(specCtx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			d := srv.Deps
			svc := &StatsService{d: d}
			m := d.monitor
			m.readServices = (&countingServices{}).read
			configure := func(root, id string) {
				t.Helper()
				Expect(config.UpdateSettings(root, func(set *config.Settings) error {
					set.PutStack(config.Stack{
						ID: id, ProjectName: "dev", ComposeFiles: []string{"compose.yml"},
						Endpoints: []config.Endpoint{{Name: "web", URL: "http://127.0.0.1:8080/"}},
					})
					set.ActiveStackID = id
					return nil
				})).To(Succeed())
				Expect(config.WriteWorkspace(d.AppDir, root)).To(Succeed())
			}
			configure(t.TempDir(), "dev")
			m.sample(specCtx)
			m.refreshServices(specCtx)
			m.client = &endpointClient{probe: func(ctx context.Context, _ endpoints.Endpoint) endpoints.Result {
				// The new workspace or stack becomes visible while the request is in flight.
				m.sample(ctx)
				m.refreshServices(ctx)
				return endpoints.Result{At: m.now(), StatusCode: 502}
			}}
			nextRoot := t.TempDir()
			for _, id := range []string{"dev", "other"} {
				configure(nextRoot, id)
				m.probe(specCtx)
				report, err := svc.Endpoints("")
				Expect(err).NotTo(HaveOccurred())
				Expect(report.StackID).To(Equal(id))
				Expect(report.Probing).To(BeTrue())
				Expect(report.Endpoints).To(HaveLen(1))
				Expect(report.Endpoints[0].Checked).To(BeFalse())
			}
		})

		ginkgo.It("reports the source of each running service", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			d := srv.Deps
			root, _, err := d.settings()
			Expect(err).NotTo(HaveOccurred())
			gittest.NewRepo(t, root, "api")
			gittest.Run(t, root+"/api", "commit", "-q", "--allow-empty", "-m", "Fix the login redirect\n\nlong body")
			d.monitor.sample(ctx)
			svc := &StatsService{d: d}
			got, err := svc.Running(ctx, "")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.StackID).To(Equal("dev"))
			Expect(got.Run.Kind).To(Equal("main"))
			Expect(got.Run.Overlay).To(Equal(""))
			byName := map[string]RunningService{}
			for _, s := range got.Services {
				byName[s.Service] = s
			}
			web := byName["web"]
			Expect(web.Repos).To(HaveLen(1))
			Expect(web.Repos[0].Repo).To(Equal("api"))
			Expect(web.Repos[0].Branch).To(Equal("main"))
			Expect(web.Repos[0].Subject).To(Equal("Fix the login redirect"))
			Expect(len(web.Repos[0].Commit)).To(BeNumerically(">=", 7))
			if db, ok := byName["db"]; !ok || db.Repos == nil || len(db.Repos) != 0 {
				ginkgo.Fail(fmt.Sprintf("db = %+v, want a service with no repos and a list, not null", db))
			}
			Expect(svc.Running(ctx, "nope")).Error().To(HaveOccurred(), "an unknown stack is running")

			// On a temporary overlay the run says so, and the repo is its worktree's.
			Expect(config.UpdateSettings(root, func(set *config.Settings) error {
				set.PutOverlay(config.Overlay{ID: "try-it", Repos: []config.OverlayRepo{{Repo: "api", Branch: "feature"}}, Temporary: &config.TemporaryOverlay{ReturnTo: ""}})
				set.ActiveOverlayID = "try-it"
				return nil
			})).To(Succeed())
			got, err = svc.Running(ctx, "")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Run.Kind).To(Equal("temporary"))
			Expect(got.Run.Overlay).To(Equal("try-it"))
			for _, s := range got.Services {
				if s.Service == "web" && s.Repos[0].Overlay != "try-it" {
					ginkgo.Fail(fmt.Sprintf("web = %+v, want the overlay's worktree", s))
				}
			}
		})

		// This spec marshals everything the dashboard reads, with a secret
		// planted where a leak would come from, and finds it nowhere.
		ginkgo.It("keeps secrets out of all dashboard payloads", func(ctx ginkgo.SpecContext) {
			t := ginkgo.GinkgoTB()
			srv, fake, clock := monitored(t)
			d := srv.Deps
			root, _, _ := d.settings()
			Expect(config.UpdateSettings(root, func(set *config.Settings) error {
				set.PutOverlay(config.Overlay{ID: "billing", Env: map[string]string{"TOKEN": secret}, Repos: []config.OverlayRepo{{Repo: "api", Branch: "main"}}})
				return nil
			})).To(Succeed())
			// A container's environment as docker would print it with a full inspect.
			fake.set(psSick, inspectSick)
			fake.mu.Lock()
			fake.stats += `{"Name":"dev-web-1","CPUPerc":"0%","MemUsage":"1MiB / 1GiB","NetIO":"0B / 0B","Env":"` + secret + `"}` + "\n"
			fake.mu.Unlock()

			// A job with a secret in its output and its error.
			info := d.Jobs.Start("up Dev", func(_ context.Context, log func(string)) error {
				log("TOKEN=" + secret)
				return errors.New("docker run -e TOKEN=" + secret + ": failed")
			})
			if done := waitJob(t, d, info, nil); done.Status != jobs.Failed || done.Error == "" {
				ginkgo.Fail(fmt.Sprintf("need a failed job with an error to check for leaks, got %+v", done))
			}

			d.monitor.sample(ctx)
			clock.advance(HistoryInterval)
			d.monitor.sample(ctx)
			d.monitor.slow(ctx)
			svc := &StatsService{d: d}
			series, _ := svc.History("", 600)
			health, _ := svc.Health("")
			running, _ := svc.Running(ctx, "")
			report, _ := svc.Endpoints("")
			payloads := map[string]any{
				"history": series, "health": health, "attention": svc.Attention(), "disk": svc.DiskUsage(),
				"endpoints": report, "running": running, "overview": svc.StacksOverview(),
				"activity": (&ActivityService{d: d}).Recent(200),
			}
			Expect(svc.Attention()).NotTo(BeEmpty(), "the attention list is empty, so the scan checks nothing")
			for name, payload := range payloads {
				out, err := json.Marshal(payload)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(out)).NotTo(ContainSubstring(secret))
				Expect(string(out)).NotTo(ContainSubstring("TOKEN"))
				Expect(string(out)).NotTo(ContainSubstring("echo "), "%s", name)
			}
			// The activity of the failed job names it and its status, not what it printed.
			found := false
			for _, it := range d.activity.Recent(50) {
				if it.Kind == activity.JobFinished && it.Status == "failed" && it.Job == info.ID {
					found = true
				}
			}
			Expect(found).To(BeTrue(), "the failed job is not in the activity")
		})

		ginkgo.It("returns empty lists before the first reading", func() {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			d := srv.Deps
			svc := &StatsService{d: d}
			// Before the first sample: empty lists, not null, which the app's types rely on.
			series, _ := svc.History("", 600)
			health, _ := svc.Health("")
			report, _ := svc.Endpoints("")
			for name, payload := range map[string]any{
				"history": series, "health": health, "attention": svc.Attention(), "overview": svc.StacksOverview(),
				"endpoints": report, "activity": (&ActivityService{d: d}).Recent(5),
			} {
				out, _ := json.Marshal(payload)
				Expect(string(out)).NotTo(ContainSubstring("null"), "%s", name)
			}
		})

		ginkgo.It("bounds recent activity requests", func() {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			for range 300 {
				srv.Deps.note(activity.Item{Kind: activity.JobStarted, Message: "x"})
			}
			Expect(len((&ActivityService{d: srv.Deps}).Recent(1_000_000))).To(Equal(activity.MaxLimit))
		})

		ginkgo.It("publishes each new activity item to clients", func() {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			var mu sync.Mutex
			var sent []activity.Item
			base := srv.Deps.Emit
			srv.Deps.Emit = func(name string, data any) {
				base(name, data)
				if it, ok := data.(activity.Item); ok && name == activity.Event {
					mu.Lock()
					sent = append(sent, it)
					mu.Unlock()
				}
			}
			srv.Deps.note(activity.Item{Kind: activity.OverlaySwitched, Message: "Switched to overlay billing", Overlay: "billing"})
			mu.Lock()
			defer mu.Unlock()
			Expect(sent).To(HaveLen(1))
			Expect(sent[0].Overlay).To(Equal("billing"))
		})

		ginkgo.It("samples from startup until stopped", func() {
			t := ginkgo.GinkgoTB()
			srv, _, _ := monitored(t)
			m := srv.Deps.monitor
			m.readServices = (&countingServices{}).read
			svc := &StatsService{d: srv.Deps}
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				m.now = time.Now
				checkSamples := func(want int) {
					t.Helper()
					synctest.Wait()
					series, err := svc.History("", 600)
					Expect(err).NotTo(HaveOccurred())
					Expect(series.Times).To(HaveLen(want))
				}
				m.Start()
				m.Start()
				defer m.Stop()
				checkSamples(1)
				time.Sleep(HistoryInterval)
				checkSamples(2)
				m.Stop()
				time.Sleep(2 * HistoryInterval)
				checkSamples(2)
			})
			Expect(svc.StacksOverview()).To(HaveLen(2))
		})
	})
}
