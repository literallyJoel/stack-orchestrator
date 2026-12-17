package stats

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func tick(at time.Time, stack string, cpu float64, containers ...Container) Tick {
	return Tick{Time: at, HostOK: true, Host: Host{CPUPercent: cpu, MemoryUsedBytes: 50, MemoryTotalBytes: 100, DiskUsedBytes: 10, DiskTotalBytes: 100}, StackID: stack, Containers: containers}
}

var _ = ginkgo.Describe("Stats history", func() {
	ginkgo.It("retains at most a day in bounded memory", func() {
		h := NewHistory(10 * time.Second)
		// Two days of samples every 10 seconds.
		for i := range 2 * 24 * 360 {
			h.Add(tick(epoch.Add(time.Duration(i)*10*time.Second), "dev", 1, Container{Container: "web-1", Service: "web"}))
		}
		if got, bound := h.Len(), 720+1440+6; got > bound {
			ginkgo.Fail(fmt.Sprintf("the history holds %d entries, want at most %d", got, bound))
		}
		now := epoch.Add(2 * 24 * time.Hour)
		day := h.Series("dev", 0, 0, now)
		Expect(day.Times).NotTo(BeEmpty())
		Expect(len(day.Times)).To(BeNumerically("<=", DefaultHistoryPoints))
		Expect(day.Times[len(day.Times)-1] - day.Times[0]).To(BeNumerically("<=", int64(HistoryWindow.Seconds())))
		hour := h.Series("dev", time.Hour, 0, now)
		Expect(hour.IntervalSeconds).To(BeNumerically("<", day.IntervalSeconds))
		Expect(len(hour.Times)).To(BeNumerically("<=", DefaultHistoryPoints))
	})

	ginkgo.It("aligns columns and leaves gaps for absent containers", func() {
		h := NewHistory(10 * time.Second)
		web := Container{Service: "web", Container: "web-1", CPUPercent: 10, MemoryBytes: 100, NetworkInBytes: 5, Restarts: 1}
		h.Add(tick(epoch, "dev", 20))                          // nothing running yet
		h.Add(tick(epoch.Add(10*time.Second), "dev", 30, web)) // web starts
		h.Add(tick(epoch.Add(20*time.Second), "other", 40, Container{Service: "x", Container: "x-1"}))
		s := h.Series("dev", time.Minute, 0, epoch.Add(30*time.Second))

		Expect(s.Times).To(HaveLen(3))
		Expect(s.Host.CPUPercent).To(HaveLen(3))
		Expect(s.Containers).To(HaveLen(1))
		Expect(s.Containers[0].Container).To(Equal("web-1"))
		c := s.Containers[0]
		for name, col := range map[string][]*float64{"cpu": c.CPUPercent, "mem": c.MemoryBytes, "in": c.NetworkInBytes, "out": c.NetworkOutBytes, "restarts": c.Restarts} {
			Expect(col).To(HaveLen(3), "%s", name)
		}
		Expect(c.CPUPercent[0]).To(BeNil())
		Expect(c.CPUPercent[2]).To(BeNil())
		Expect(c.CPUPercent[1]).NotTo(BeNil())
		Expect(*c.CPUPercent[1]).To(BeNumerically("==", 10))
		Expect(*s.Host.CPUPercent[2]).To(BeNumerically("==", 40))
		Expect(s.HostMemoryTotalBytes).To(BeNumerically("==", 100))
		Expect(s.HostDiskTotalBytes).To(BeNumerically("==", 100))
		// Nulls survive JSON, and nothing is a null list.
		out, _ := json.Marshal(s)
		var back map[string]any
		Expect(json.Unmarshal(out, &back)).To(Succeed())
		empty, _ := json.Marshal(NewHistory(time.Second).Series("dev", 0, 0, epoch))
		for _, field := range []string{`"times":[]`, `"containers":[]`, `"cpuPercent":[]`} {
			Expect(string(empty)).To(ContainSubstring(field))
		}
	})

	ginkgo.It("averages samples and keeps the latest counters", func() {
		h := NewHistory(10 * time.Second)
		for i, cpu := range []float64{10, 20, 30, 40} {
			h.Add(tick(epoch.Add(time.Duration(i)*10*time.Second), "dev", cpu,
				Container{Service: "web", Container: "web-1", CPUPercent: cpu, NetworkInBytes: uint64(i + 1), Restarts: i}))
		}
		// Two points in a minute-wide window, so each takes two samples.
		s := h.Series("dev", 40*time.Second, 2, epoch.Add(40*time.Second))
		Expect(s.Times).To(HaveLen(2))
		Expect(*s.Host.CPUPercent[0]).To(BeNumerically("==", 15))
		c := s.Containers[0]
		Expect(*c.NetworkInBytes[1]).To(BeNumerically("==", 4))
		Expect(*c.Restarts[1]).To(BeNumerically("==", 3))
	})

	ginkgo.It("limits the containers in each sample", func() {
		h := NewHistory(10 * time.Second)
		var many []Container
		for i := range maxContainers + 20 {
			many = append(many, Container{Container: string(rune('a'+i%26)) + string(rune('a'+i/26)), Service: "s"})
		}
		h.Add(tick(epoch, "dev", 1, many...))
		Expect(h.Series("dev", time.Hour, 0, epoch.Add(time.Second)).Containers).To(HaveLen(maxContainers))
	})
})
