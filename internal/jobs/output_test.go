package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"testing/synctest"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func describeOutput(suite *testing.T) {
	ginkgo.Describe("Job manager", func() {
		ginkgo.It("serialises missing output as an empty array", func(specCtx ginkgo.SpecContext) {
			m := NewManager(nil)
			info := m.Start("quiet", func(ctx context.Context, log func(string)) error { return nil })
			Expect(m.Wait(specCtx, info.ID)).Error().NotTo(HaveOccurred())
			out, err := m.Output(info.ID)
			Expect(err).NotTo(HaveOccurred())
			b, _ := json.Marshal(out)
			Expect(string(b)).To(Equal("[]"))
		})

		ginkgo.It("returns on completion or when the caller stops waiting", func(specCtx ginkgo.SpecContext) {
			m := NewManager(nil)
			release := make(chan struct{})
			info := m.Start("slow", func(ctx context.Context, log func(string)) error { <-release; return nil })

			short, cancel := context.WithCancel(specCtx)
			cancel()
			if got, err := m.Wait(short, info.ID); err != nil || got.Status != Running {
				ginkgo.Fail(fmt.Sprintf("a wait that runs out should report the job still running: %+v, %v", got, err))
			}
			close(release)
			if got, err := m.Wait(context.Background(), info.ID); err != nil || got.Status != Succeeded {
				ginkgo.Fail(fmt.Sprintf("got %+v, %v", got, err))
			}
			Expect(m.Wait(context.Background(), "nope")).Error().To(HaveOccurred(), "an unknown job was waited on")
		})

		ginkgo.It("can time out during shutdown and rejects late work", func(specCtx ginkgo.SpecContext) {
			m := NewManager(nil)
			release := make(chan struct{})
			job := m.Start("blocked", func(ctx context.Context, log func(string)) error {
				<-release
				return ctx.Err()
			})
			ctx, cancel := context.WithCancel(specCtx)
			cancel()
			err := m.Shutdown(ctx)
			close(release)
			Expect(err).To(Equal(context.Canceled))
			lateStarted := make(chan struct{})
			late := m.Start("late", func(context.Context, func(string)) error {
				close(lateStarted)
				return nil
			})
			for _, id := range []string{job.ID, late.ID} {
				if got, err := m.Wait(specCtx, id); err != nil || got.Status != Cancelled {
					ginkgo.Fail(fmt.Sprintf("job %s: %+v, %v", id, got, err))
				}
			}
			Expect(lateStarted).NotTo(BeClosed(), "started work after shutdown")
		})

		ginkgo.It("waits for the completion hook before returning", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				m := NewManager(nil)
				started, release := make(chan struct{}), make(chan struct{})
				info := m.StartWithCompletion("hooked", func(context.Context, func(string)) error { return nil }, func(Info) {
					close(started)
					<-release
				})
				<-started
				waited := make(chan error, 1)
				go func() { _, err := m.Wait(t.Context(), info.ID); waited <- err }()
				synctest.Wait()
				select {
				case <-waited:
					close(release)
					ginkgo.Fail("Wait returned before the completion hook finished")
				default:
				}
				close(release)
				Expect(<-waited).To(Succeed())
			})
		})
	})
}
