package server

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func describeServicesStats(suite *testing.T) {
	ginkgo.Describe("Stats subscriptions", func() {
		ginkgo.It("end when the app disconnects", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				var samples atomic.Int32
				svc := &StatsService{sampler: stats.NewSampler(
					func(context.Context) (stats.Snapshot, error) { return stats.Snapshot{}, nil },
					func(stats.Snapshot) { samples.Add(1) },
					statsInterval, statsGrace)}
				srv := rpc.NewServer(func() rpc.Hello { return rpc.Hello{Protocol: rpc.Protocol} })
				srv.ConnContext = connContext
				srv.Register("StatsService", svc)

				a, b := net.Pipe()
				go srv.ServeConn(a)
				app, err := rpc.NewClient(t.Context(), b, nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(app.Call(t.Context(), "StatsService.Watch", nil, true)).To(Succeed())

				synctest.Wait()
				Expect(samples.Load()).NotTo(BeNumerically("==", 0), "watching did not start sampling")

				// The app leaves without explicitly unwatching.
				app.Close()
				synctest.Wait()
				time.Sleep(statsGrace + statsInterval)
				synctest.Wait()
				before := samples.Load()
				time.Sleep(2 * statsInterval)
				synctest.Wait()
				Expect(samples.Load()).To(Equal(before), "sampling continued after the app disconnected")
			})
		})
	})
}
