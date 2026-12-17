package approvals

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func describeApproval(suite *testing.T) {
	ginkgo.Describe("Approval broker", func() {
		ginkgo.It("declines unanswered requests when they expire", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				b := &Broker{Timeout: time.Minute}
				done := make(chan bool, 1)
				go func() { done <- b.Approve(t.Context(), Request{ID: "x"}) }()
				synctest.Wait()
				if pending := b.Pending(); len(pending) != 1 || pending[0].ID != "x" {
					ginkgo.Fail(fmt.Sprintf("pending before timeout: %+v", pending))
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				select {
				case approved := <-done:
					Expect(approved).To(BeFalse(), "an unanswered request was approved")
				default:
					ginkgo.Fail("request did not expire")
				}
				Expect(b.Pending()).To(BeEmpty())
				Expect(b.Decide("x", true)).NotTo(BeNil())
			})
		})

		ginkgo.It("declines all pending requests on invalidation", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				b := &Broker{}
				done := make(chan bool, 2)
				for _, id := range []string{"a", "b"} {
					go func() { done <- b.Approve(t.Context(), Request{ID: id}) }()
				}
				synctest.Wait()
				Expect(b.Pending()).To(HaveLen(2), "missing requests")
				Expect(b.Approve(t.Context(), Request{ID: "a"})).To(BeFalse(), "duplicate request accepted")
				b.Invalidate()
				synctest.Wait()
				Expect(done).To(HaveLen(2))
				Expect(<-done).To(BeFalse())
				Expect(<-done).To(BeFalse())
				Expect(b.Pending()).To(BeEmpty())
			})
		})

		ginkgo.It("returns the answer and closes the request", func() {
			events := make(chan string, 2)
			b := &Broker{Emit: func(name string, _ any) { events <- name }}
			done := make(chan bool, 1)
			go func() { done <- b.Approve(context.Background(), Request{ID: "req-1"}) }()
			select {
			case name := <-events:
				Expect(name).To(Equal(RequestedEvent))
			case <-time.After(5 * time.Second):
				ginkgo.Fail("missing approval request")
			}
			Expect(b.Decide("req-1", true)).To(Succeed())
			Expect(<-done).To(BeTrue(), "approval was not returned")
			select {
			case name := <-events:
				Expect(name).To(Equal(ClosedEvent))
			default:
				ginkgo.Fail("missing approval closure")
			}
			Expect(b.Decide("req-1", true)).To(HaveOccurred(), "a closed request accepted an answer")
		})
	})
}
