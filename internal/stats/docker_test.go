package stats

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const listOutput = "dev\tweb\tdev-web-1\trunning\tUp 2 hours (unhealthy)\t0.0.0.0:8080->80/tcp, :::8080->80/tcp\n" +
	"dev\tdb\tdev-db-1\trunning\tUp 2 hours (healthy)\t5432/tcp\n" +
	"dev\tmigrate\tdev-migrate-1\texited\tExited (0) 2 hours ago\t\n" +
	"other\tapi\tother-api-1\trunning\tUp 5 seconds (health: starting)\t\n"

// inspectOutput is what docker prints for the inspect format, a line per container.
const inspectOutput = "/dev-web-1\t3\trunning\tunhealthy\t2026-01-01T10:00:00.123456789Z\t2026-01-01T09:00:00Z\t137\ttrue\n" +
	"/dev-migrate-1\t0\texited\tunhealthy\t2026-01-01T08:00:00Z\t2026-01-01T08:01:00Z\t0\tfalse\n" +
	"/dev-new-1\t0\tcreated\tnone\t0001-01-01T00:00:00Z\t0001-01-01T00:00:00Z\t0\tfalse\n"

const dfOutput = `{"Active":"3","Reclaimable":"1.5GB (30%)","Size":"5GB","TotalCount":"10","Type":"Images"}
{"Active":"2","Reclaimable":"0B","Size":"20.48kB","TotalCount":"2","Type":"Containers"}
{"Active":"1","Reclaimable":"500MB (50%)","Size":"1GB","TotalCount":"4","Type":"Local Volumes"}
{"Active":"0","Reclaimable":"2GB","Size":"2GB","TotalCount":"30","Type":"Build Cache"}
`

var _ = ginkgo.Describe("Docker metrics", func() {
	ginkgo.It("read Compose containers and health from docker ps", func(ctx ginkgo.SpecContext) {
		var asked []string
		docker := func(_ context.Context, args ...string) (string, error) {
			asked = args
			return listOutput, nil
		}
		got, err := List(ctx, docker)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(4))
		want := map[string]string{"dev-web-1": HealthUnhealthy, "dev-db-1": HealthHealthy, "dev-migrate-1": HealthNone, "other-api-1": HealthStarting}
		for _, c := range got {
			Expect(c.Health).To(Equal(want[c.Container]))
		}
		Expect(got[0].Project).To(Equal("dev"))
		Expect(got[0].Service).To(Equal("web"))
		Expect(got[0].State).To(Equal("running"))
		Expect(got[0].Ports).To(ContainSubstring("8080->80"))
		Expect(strings.Join(asked[:3], " ")).To(Equal("ps --all --filter"))
	})

	ginkgo.It("combine health details and resource usage", func(ctx ginkgo.SpecContext) {
		var calls [][]string
		docker := func(_ context.Context, args ...string) (string, error) {
			calls = append(calls, args)
			switch args[0] {
			case "inspect":
				return inspectOutput, nil
			case "stats":
				return `{"Name":"dev-web-1","CPUPerc":"12.50%","MemUsage":"100MiB / 1GiB","NetIO":"1kB / 2kB"}` + "\n", nil
			}
			ginkgo.Fail(fmt.Sprintf("unexpected docker %v", args))
			return "", nil
		}
		listed := []Listed{
			{Container: "dev-web-1", Service: "web", State: "running"},
			{Container: "dev-migrate-1", Service: "migrate", State: "exited"},
			{Container: "dev-new-1", Service: "new", State: "created"},
		}
		usage, states, err := Measure(ctx, docker, listed)
		Expect(err).NotTo(HaveOccurred())
		Expect(calls).To(HaveLen(2))
		// Only the running container is measured with stats.
		if got := calls[1][len(calls[1])-1]; got != "dev-web-1" || len(calls[1]) != 5 {
			ginkgo.Fail(fmt.Sprintf("stats asked for %v", calls[1]))
		}
		Expect(usage).To(HaveLen(1))
		Expect(usage[0].Service).To(Equal("web"))
		Expect(usage[0].Restarts).To(BeNumerically("==", 3))
		Expect(usage[0].CPUPercent).To(BeNumerically("==", 12.5))
		web := states[0]
		Expect(web.State).To(Equal("running"))
		Expect(web.Health).To(Equal(HealthUnhealthy))
		Expect(web.ExitCode).To(BeNumerically("==", 137))
		Expect(web.OOMKilled).To(BeTrue())
		Expect(web.Restarts).To(BeNumerically("==", 3))
		Expect(web.StartedAt).NotTo(BeNil())
		Expect(web.StartedAt.Equal(time.Date(2026, 1, 1, 10, 0, 0, 123456789, time.UTC))).To(BeTrue())
		Expect(web.FinishedAt).To(BeNil())
		Expect(web.LastRestartAt).NotTo(BeNil())
		Expect(web.LastRestartAt.Equal(*web.StartedAt)).To(BeTrue())
		migrate := states[1]
		Expect(migrate.State).To(Equal("exited"))
		Expect(migrate.Health).To(Equal(HealthNone))
		Expect(migrate.FinishedAt).NotTo(BeNil())
		Expect(migrate.LastRestartAt).To(BeNil())
		Expect(migrate.ExitCode).To(BeNumerically("==", 0))
		if created := states[2]; created.StartedAt != nil || created.FinishedAt != nil {
			ginkgo.Fail(fmt.Sprintf("a container that never started has times: %+v", created))
		}
	})

	// This spec keeps secrets out of what the dashboard shows: docker inspect's
	// full output holds a container's environment, so the format names only the
	// fields ContainerState has.
	ginkgo.It("exclude environment and configuration from inspection", func(ctx ginkgo.SpecContext) {
		var format string
		docker := func(_ context.Context, args ...string) (string, error) {
			if args[0] == "inspect" {
				format = args[2]
				return "", nil
			}
			return "", nil
		}
		_, _, _ = Measure(ctx, docker, []Listed{{Container: "a", State: "exited"}})
		for _, forbidden := range []string{"Config", "Env", "Cmd", "Args", "Mounts", "HostConfig", "json"} {
			Expect(format).NotTo(ContainSubstring(forbidden))
		}
		Expect(format).To(ContainSubstring(".State."))
	})

	ginkgo.It("skip Docker when there are no containers", func(ctx ginkgo.SpecContext) {
		docker := func(context.Context, ...string) (string, error) {
			ginkgo.Fail("docker was called")
			return "", nil
		}
		usage, states, err := Measure(ctx, docker, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(usage).NotTo(BeNil())
		Expect(states).NotTo(BeNil())
		Expect(len(usage) + len(states)).To(BeNumerically("==", 0))
	})

	ginkgo.It("reject malformed state lines", func() {
		Expect(parseStates("/a\tx\trunning\n", nil)).Error().To(HaveOccurred(), "a short line was accepted")
	})

	ginkgo.It("read disk usage from system df", func(ctx ginkgo.SpecContext) {
		now := time.Now()
		got, err := DockerDiskUsage(ctx, func(_ context.Context, args ...string) (string, error) {
			Expect(strings.Join(args[:2], " ")).To(Equal("system df"))
			return dfOutput, nil
		}, now)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Images).To(Equal((DiskKind{Count: 10, Active: 3, SizeBytes: 5_000_000_000, ReclaimableBytes: 1_500_000_000})))
		Expect(got.Containers.SizeBytes).To(BeNumerically("==", 20480))
		Expect(got.BuildCache.ReclaimableBytes).To(BeNumerically("==", 2_000_000_000))
		Expect(got.TotalBytes).To(BeNumerically("==", 5_000_000_000+20480+1_000_000_000+2_000_000_000))
		Expect(got.ReclaimableBytes).To(BeNumerically("==", 4_000_000_000))
		Expect(got.Time.Equal(now)).To(BeTrue())
	})

	ginkgo.It("reject output without usage data", func() {
		Expect(parseDiskUsage("\n")).Error().To(HaveOccurred(), "empty output was accepted")
		Expect(parseDiskUsage(`{"Type":"Images","TotalCount":"x","Active":"1","Size":"1GB","Reclaimable":"0B"}`)).Error().To(HaveOccurred(), "a bad count was accepted")
	})
})
