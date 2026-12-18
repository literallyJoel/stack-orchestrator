package activity

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Activity log", func() {
	ginkgo.It("caps the log and returns newest entries first", func() {
		l := New()
		var seen atomic.Int32
		l.OnAdd = func(Item) { seen.Add(1) }
		for i := range Capacity + 100 {
			l.Add(Item{Kind: JobStarted, Message: strings.Repeat("x", i%3)})
		}
		Expect(l.Len()).To(Equal(Capacity))
		Expect(seen.Load()).To(BeNumerically("==", Capacity+100))
		recent := l.Recent(0)
		Expect(recent).To(HaveLen(DefaultLimit))
		Expect(recent[0].ID).To(BeNumerically("==", Capacity+100))
		Expect(recent[1].ID).To(BeNumerically("==", Capacity+99))
		Expect(l.Recent(10_000)).To(HaveLen(MaxLimit))
		Expect(l.Recent(-3)).To(HaveLen(DefaultLimit))
		oldest := l.Recent(MaxLimit)
		Expect(oldest[len(oldest)-1].ID).To(BeNumerically(">", 100))
		if empty := New().Recent(5); empty == nil || len(empty) != 0 {
			ginkgo.Fail(fmt.Sprintf("an empty log returned %v", empty))
		}
	})

	ginkgo.It("clips text and fills in missing timestamps", func() {
		l := New()
		it := l.Add(Item{Message: "line one\nline two " + strings.Repeat("é", 500), Service: strings.Repeat("s", 500)})
		Expect(it.Message).NotTo(ContainSubstring("\n"))
		Expect([]rune(it.Message)).To(HaveLen(maxText))
		Expect([]rune(it.Service)).To(HaveLen(maxText))
		Expect(it.Time.IsZero()).To(BeFalse())
		Expect(it.Severity).To(Equal(Info))
		Expect(it.ID).To(BeNumerically("==", 1))
	})

	ginkgo.It("omits job output and error details", func() {
		start := time.Now()
		end := start.Add(time.Minute)
		failed := jobs.Info{ID: "job-7", Title: "up Dev", Status: jobs.Failed, StartedAt: start, EndedAt: end, Error: "docker run -e TOKEN=hunter2 failed"}
		it, ok := FromJob(failed)
		Expect(ok).To(BeTrue())
		Expect(it.Kind).To(Equal(JobFinished))
		Expect(it.Severity).To(Equal(Error))
		Expect(it.Status).To(Equal("failed"))
		Expect(it.Job).To(Equal("job-7"))
		Expect(it.Time.Equal(end)).To(BeTrue())
		Expect(it.Message).NotTo(ContainSubstring("hunter2"))
		Expect(it.Message).NotTo(ContainSubstring("TOKEN"))

		running, _ := FromJob(jobs.Info{ID: "job-8", Title: "build", Status: jobs.Running, StartedAt: start})
		Expect(running.Kind).To(Equal(JobStarted))
		Expect(running.Time.Equal(start)).To(BeTrue())
		for title, want := range map[string][2]string{
			"roll out dev to main": {DeployStarted, DeployFinished},
			"roll back dev":        {RollbackStarted, RollbackFinished},
		} {
			s, _ := FromJob(jobs.Info{Title: title, Status: jobs.Running})
			f, _ := FromJob(jobs.Info{Title: title, Status: jobs.Succeeded})
			Expect(s.Kind).To(Equal(want[0]))
			Expect(f.Kind).To(Equal(want[1]))
			Expect(f.Severity).To(Equal(Success))
		}
		if c, _ := FromJob(jobs.Info{Title: "x", Status: jobs.Cancelled}); c.Severity != Warning || c.Status != "cancelled" {
			ginkgo.Fail(fmt.Sprintf("cancelled = %+v", c))
		}
		if _, ok := FromJob(jobs.Info{Title: "logs web", Status: jobs.Running}); ok {
			ginkgo.Fail("a job that follows a log was recorded")
		}
	})

	ginkgo.It("updates an item in place and publishes it again", func() {
		l := New()
		var sent []Item
		l.OnAdd = func(it Item) { sent = append(sent, it) }
		first := l.Add(Item{Kind: ContainerRestarted, Message: "web restarted"})
		l.Add(Item{Kind: JobStarted, Message: "newer"})
		got, ok := l.Update(first.ID, func(it *Item) {
			it.ID = 99 // an update cannot move an item
			it.Message, it.Count = "web restarted 2 times", 2
		})
		Expect(ok).To(BeTrue())
		Expect(got.ID).To(Equal(first.ID))
		Expect(got.Count).To(BeNumerically("==", 2))
		recent := l.Recent(10)
		Expect(recent).To(HaveLen(2))
		Expect(recent[1].Message).To(Equal("web restarted 2 times"))
		Expect(recent[0].Message).To(Equal("newer"))
		Expect(l.Len()).To(BeNumerically("==", 2))
		Expect(sent).To(HaveLen(3))
		Expect(sent[2].ID).To(Equal(first.ID))
		Expect(sent[2].Message).To(Equal("web restarted 2 times"))
		if _, ok := l.Update(12345, func(*Item) { ginkgo.Fail("changed an item that is not there") }); ok {
			ginkgo.Fail("updated an item that is not there")
		}
		// An item pushed out of the log cannot be updated.
		for range Capacity {
			l.Add(Item{Kind: JobStarted})
		}
		if _, ok := l.Update(first.ID, func(*Item) {}); ok {
			ginkgo.Fail("updated an item the log dropped")
		}
	})
})
