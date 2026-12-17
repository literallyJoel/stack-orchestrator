package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// countingServices makes the monitor's reading of the services count the times
// it is made, each of which runs the stack's compose hook.
type countingServices struct {
	mu    sync.Mutex
	reads int
	err   error
}

func (c *countingServices) read(context.Context, running) ([]compose.Service, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	if c.err != nil {
		return nil, c.err
	}
	return []compose.Service{{Name: "web"}, {Name: "db"}}, nil
}

func (c *countingServices) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

// inspectRestarting is docker inspect's answer for a web container that has
// restarted n times, and a db that has not.
func inspectRestarting(n int) string {
	return fmt.Sprintf("/dev-web-1\t%d\trunning\tnone\t2026-01-01T10:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n", n) +
		"/dev-db-1\t0\trunning\tnone\t2026-01-01T10:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n"
}

func restartItems(d *Deps) []activity.Item {
	var out []activity.Item
	for _, it := range d.activity.Recent(activity.MaxLimit) {
		if it.Kind == activity.ContainerRestarted {
			out = append(out, it)
		}
	}
	return out
}

var _ = ginkgo.Describe("Monitor refresh", func() {
	ginkgo.It("runs the Compose hook only when something changes", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, fake, clock := monitored(t)
		d := srv.Deps
		root, _, err := d.settings()
		Expect(err).NotTo(HaveOccurred())
		file := filepath.Join(root, "compose.yml")
		Expect(os.WriteFile(file, []byte("services: {}\n"), 0o600)).To(Succeed())
		reads := &countingServices{}
		d.monitor.readServices = reads.read
		slow := func() {
			d.monitor.sample(ctx)
			d.monitor.slow(ctx)
		}

		// No containers, no reading.
		fake.set("", "")
		slow()
		Expect(reads.count()).To(BeNumerically("==", 0))
		// The containers appear: the first reading.
		fake.set(psHealthy, inspectHealthy)
		slow()
		Expect(reads.count()).To(BeNumerically("==", 1))
		// Hours go by, as many ticks of the slow loop: nothing is read.
		for range 500 {
			clock.advance(time.Minute)
			slow()
		}
		Expect(reads.count()).To(BeNumerically("==", 1))
		if svc := (&StatsService{d: d}).StacksOverview(); svc[0].Total != 2 {
			ginkgo.Fail(fmt.Sprintf("the cached services are not in the overview: %+v", svc[0]))
		}

		// The compose file is edited.
		Expect(os.WriteFile(file, []byte("services:\n  web: {}\n"), 0o600)).To(Succeed())
		later := clock.now().Add(time.Hour)
		Expect(os.Chtimes(file, later, later)).To(Succeed())
		slow()
		Expect(reads.count()).To(BeNumerically("==", 2))
		slow()
		Expect(reads.count()).To(BeNumerically("==", 2))

		// The settings change, as when the hook's inputs may have.
		d.Emit(ConfigChangedEvent, true)
		slow()
		Expect(reads.count()).To(BeNumerically("==", 3))
		slow()
		Expect(reads.count()).To(BeNumerically("==", 3))

		// The hook changes.
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			st, err := set.FindStack("dev")
			if err != nil {
				return err
			}
			st.ComposeHook = "echo changed"
			set.PutStack(st)
			return nil
		})).To(Succeed())
		slow()
		Expect(reads.count()).To(BeNumerically("==", 4))

		// The active stack is another one, which has containers: its own reading.
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.ActiveStackID = "other"
			return nil
		})).To(Succeed())
		slow()
		slow()
		Expect(reads.count()).To(BeNumerically("==", 5))
	})

	ginkgo.It("defers retrying failed service discovery until containers return", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, fake, clock := monitored(t)
		d := srv.Deps
		reads := &countingServices{err: errors.New("compose hook failed")}
		d.monitor.readServices = reads.read
		slow := func() {
			clock.advance(time.Minute)
			d.monitor.sample(ctx)
			d.monitor.slow(ctx)
		}
		for range 20 {
			slow()
		}
		Expect(reads.count()).To(BeNumerically("==", 1))
		fake.set("", "")
		slow()
		fake.set(psHealthy, inspectHealthy)
		reads.mu.Lock()
		reads.err = nil
		reads.mu.Unlock()
		slow()
		slow()
		Expect(reads.count()).To(BeNumerically("==", 2))
	})

	ginkgo.It("updates a single activity item for a restart loop", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, fake, clock := monitored(t)
		d := srv.Deps
		var mu sync.Mutex
		var sent []activity.Item
		base := d.Emit
		d.Emit = func(name string, data any) {
			base(name, data)
			if it, ok := data.(activity.Item); ok && name == activity.Event && it.Kind == activity.ContainerRestarted {
				mu.Lock()
				sent = append(sent, it)
				mu.Unlock()
			}
		}
		d.monitor.sample(ctx)
		start := clock.now()

		// A restart every minute for a day: far more than the log holds.
		for n := 1; n <= 24*60; n++ {
			clock.advance(time.Minute)
			fake.set(psHealthy, inspectRestarting(n))
			d.monitor.sample(ctx)
			if n == 1 {
				items := restartItems(d)
				Expect(items).To(HaveLen(1))
				Expect(items[0].Message).To(Equal("web restarted"))
				Expect(items[0].Count).To(BeNumerically("==", 1))
			}
		}
		items := restartItems(d)
		Expect(items).To(HaveLen(1))
		Expect(d.activity.Len()).To(BeNumerically("<=", 5))
		it := items[0]
		Expect(it.Message).To(Equal("web restarted 1440 times"))
		Expect(it.Count).To(BeNumerically("==", 1440))
		Expect(it.Since.Equal(start.Add(time.Minute))).To(BeTrue())
		Expect(it.Time.Equal(clock.now())).To(BeTrue())
		mu.Lock()
		Expect(sent).To(HaveLen(1440))
		Expect(sent[0].ID).To(Equal(it.ID))
		Expect(sent[len(sent)-1].ID).To(Equal(it.ID))
		Expect(sent[len(sent)-1].Count).To(BeNumerically("==", 1440))
		mu.Unlock()

		// Several restarts between two samples count as many.
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(1440+3))
		d.monitor.sample(ctx)
		if items = restartItems(d); len(items) != 1 || items[0].Count != 1443 {
			ginkgo.Fail(fmt.Sprintf("after a jump of 3: %+v", items))
		}

		// The container is stable for a while, then restarts: a new item.
		clock.advance(RestartQuiet + time.Minute)
		fake.set(psHealthy, inspectRestarting(1443))
		d.monitor.sample(ctx)
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(1444))
		d.monitor.sample(ctx)
		items = restartItems(d)
		Expect(items).To(HaveLen(2))
		Expect(items[0].Message).To(Equal("web restarted"))
		Expect(items[0].ID).To(BeNumerically(">", items[1].ID))
		Expect(items[1].Count).To(BeNumerically("==", 1443))

		// The container is made again (docker counts from 0), and restarts: new again.
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(0))
		d.monitor.sample(ctx)
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(1))
		d.monitor.sample(ctx)
		if items = restartItems(d); len(items) != 3 || items[0].Count != 1 || strings.Contains(items[0].Message, "times") {
			ginkgo.Fail(fmt.Sprintf("after the container was made again: %+v", items))
		}
	})

	ginkgo.It("avoids flooding a busy log during a restart loop", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, fake, clock := monitored(t)
		d := srv.Deps
		d.monitor.sample(ctx)
		d.note(activity.Item{Kind: activity.OverlaySwitched, Message: "Switched to overlay billing"})
		// The loop's item is pushed out of the log by a lot of other items: the loop
		// goes on in a new one rather than failing.
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(1))
		d.monitor.sample(ctx)
		for range activity.Capacity {
			d.note(activity.Item{Kind: activity.JobStarted, Message: "job"})
		}
		clock.advance(time.Minute)
		fake.set(psHealthy, inspectRestarting(2))
		d.monitor.sample(ctx)
		items := restartItems(d)
		Expect(items).To(HaveLen(1))
		Expect(items[0].Count).To(BeNumerically("==", 1))
		Expect(d.activity.Len()).To(Equal(activity.Capacity))
	})

	ginkgo.It("isolates running services across stacks and workspaces", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, _, _ := monitored(t)
		d := srv.Deps
		d.monitor.readServices = (&countingServices{}).read
		d.monitor.sample(ctx)
		d.monitor.refreshServices(ctx)
		svc := &StatsService{d: d}
		services := func(stack string) []RunningService {
			t.Helper()
			got, err := svc.Running(ctx, stack)
			Expect(err).NotTo(HaveOccurred())
			return got.Services
		}
		Expect(services("")).To(HaveLen(2))
		Expect(services("other")).To(BeEmpty())

		root := t.TempDir()
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "dev", Name: "New dev", ProjectName: "new", ComposeFiles: []string{"compose.yml"}})
			set.ActiveStackID = "dev"
			return nil
		})).To(Succeed())
		Expect(config.WriteWorkspace(d.AppDir, root)).To(Succeed())
		Expect(services("")).To(BeEmpty())
	})

	ginkgo.It("retains a cache per stack when switching between them", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, _, clock := monitored(t)
		d := srv.Deps
		root, _, err := d.settings()
		Expect(err).NotTo(HaveOccurred())
		svc := &StatsService{d: d}
		subject := func() string {
			got, err := svc.Running(ctx, "dev")
			Expect(err).NotTo(HaveOccurred())
			for _, s := range got.Services {
				if s.Service == "web" {
					return s.Repos[0].Subject
				}
			}
			ginkgo.Fail("no web service")
			return ""
		}
		gittest.NewRepo(t, root, "api")
		gittest.Run(t, root+"/api", "commit", "-q", "--allow-empty", "-m", "first")
		Expect(subject()).To(Equal("first"))
		gittest.Run(t, root+"/api", "commit", "-q", "--allow-empty", "-m", "second")
		// Asking for the other stack, and unknown ones, in between does not drop dev's.
		for range 20 {
			Expect(svc.Running(ctx, "other")).Error().NotTo(HaveOccurred())
			Expect(svc.Running(ctx, "nope")).Error().To(HaveOccurred(), "an unknown stack is running")
			Expect(subject()).To(Equal("first"))
		}
		Expect(len(d.runningCache.entries)).To(BeNumerically("==", 2))
		clock.advance(runningCacheTTL + time.Second)
		Expect(subject()).To(Equal("second"))
		gittest.Run(t, root+"/api", "commit", "-q", "--allow-empty", "-m", "checked out before failure")
		d.Emit(jobs.UpdateEvent, jobs.Info{ID: "job-1", Status: jobs.Failed})
		Expect(subject()).To(Equal("checked out before failure"))
	})
})
