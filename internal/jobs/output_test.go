package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Job manager", func() {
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
})
