package stats

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func describeSampler(suite *testing.T) {
	ginkgo.Describe("Stats sampler", func() {
		ginkgo.Context("shares one sampler and stops after the last watcher leaves", func() {
			const interval, grace = time.Second, 10 * time.Second
			for _, tc := range []struct {
				name  string
				leave func(*Sampler, chan struct{})
			}{
				{"unsubscribe", func(s *Sampler, c chan struct{}) { s.Watch(c, false) }},
				{"disconnect", func(_ *Sampler, c chan struct{}) { close(c) }},
			} {
				ginkgo.It(tc.name, func() {
					synctest.Test(suite, func(t *testing.T) {
						defer ginkgo.GinkgoRecover()
						var published atomic.Int32
						s := NewSampler(func(context.Context) (Snapshot, error) { return Snapshot{}, nil }, func(Snapshot) { published.Add(1) }, interval, grace)
						first, second := make(chan struct{}), make(chan struct{})
						s.Watch(first, true)
						s.Watch(first, true)
						s.Watch(second, true)
						synctest.Wait()
						Expect(published.Load()).To(BeNumerically("==", 1))
						s.Watch(first, false)
						time.Sleep(grace + interval)
						synctest.Wait()
						Expect(published.Load()).To(BeNumerically(">", 1), "lost remaining watcher")
						before := published.Load()
						tc.leave(s, second)
						synctest.Wait()
						time.Sleep(grace / 2)
						synctest.Wait()
						Expect(published.Load()).NotTo(Equal(before), "stopped during grace period")
						time.Sleep(grace)
						synctest.Wait()
						stopped := published.Load()
						time.Sleep(2 * interval)
						synctest.Wait()
						Expect(published.Load()).To(Equal(stopped), "continued after grace expired")
					})
				})
			}
		})

		ginkgo.It("recovers from a failed sample when a watcher returns", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				var attempts, published atomic.Int32
				s := NewSampler(func(context.Context) (Snapshot, error) {
					if attempts.Add(1) == 1 {
						return Snapshot{}, errors.New("temporarily unavailable")
					}
					return Snapshot{}, nil
				}, func(Snapshot) { published.Add(1) }, time.Second, 10*time.Second)
				conn := make(chan struct{})
				s.Watch(conn, true)
				synctest.Wait()
				Expect(attempts.Load()).To(BeNumerically("==", 1))
				Expect(published.Load()).To(BeNumerically("==", 0))
				s.Watch(conn, false)
				time.Sleep(3 * time.Second)
				s.Watch(conn, true)
				time.Sleep(9 * time.Second)
				synctest.Wait()
				Expect(published.Load()).To(BeNumerically("==", 12))
				close(conn)
				synctest.Wait()
				time.Sleep(11 * time.Second)
				synctest.Wait()
			})
		})
	})
}
