package main

import (
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/stackstate"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Deployment log context", func() {
	ginkgo.It("reports only the requested stack's transitions and keeps failure output private", func() {
		s, _ := testService(ginkgo.GinkgoTB())
		now := time.Now().UTC()
		q := logging.Request{Stack: "shop", Start: now.Add(-time.Minute), End: now, Limit: 5}
		r := Rollout{Stack: "shop", Kind: "rollout", Ref: "v2", Status: failed, Job: "j1", Error: "private build output",
			Commits: map[string]string{"api": "abc"}, StartedAt: now.Add(-2 * time.Minute), EndedAt: now.Add(-time.Second)}
		previous := Rollout{Kind: "rollback", Status: succeeded, EndedAt: q.Start, Commits: map[string]string{"api": "previous"}}
		Expect(s.history.add(stackstate.Key("/first", "shop"), record{Rollout: previous})).To(Succeed())
		for _, key := range []string{"/first/shop", "/second/shop", "/first/other"} {
			Expect(s.history.add(key, record{Rollout: r})).To(Succeed())
		}
		s.running[stackstate.Key("/first", "shop")] = Rollout{Kind: "rollback", Job: "j2", StartedAt: now}
		events, err := s.logEntries(ginkgo.GinkgoTB().Context(), q)
		Expect(err).NotTo(HaveOccurred())
		Expect(events).To(HaveLen(3))
		Expect(events[0].Message).To(Equal("rollback started"))
		Expect(events[0].Marker).To(Equal("Rollback"))
		Expect(events[1].Marker).To(Equal("Deployment"))
		Expect(events[1].Level).To(Equal("error"))
		Expect(events[1].Message).To(Equal("rollout v2 failed"))
		Expect(events[1].Fields).To(HaveKeyWithValue("attempt.api", "abc"))
		Expect(events[1].Fields).NotTo(HaveKey("commit.api"))
		Expect(events[2].Fields).To(HaveKeyWithValue("commit.api", "previous"))
		Expect(events[1].Fields).NotTo(ContainElement(r.Error))
		q.Limit = 1
		events, err = s.logEntries(ginkgo.GinkgoTB().Context(), q)
		Expect(err).NotTo(HaveOccurred())
		Expect(events).To(HaveExactElements(HaveField("Message", "rollback started")))
	})
})
