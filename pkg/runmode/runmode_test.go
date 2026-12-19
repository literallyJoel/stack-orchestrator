package runmode

import (
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Run mode", func() {
	ginkgo.It("enforces the permission ceiling", func() {
		cases := []struct {
			mode, ceiling string
			want          bool
		}{
			{Supervised, Supervised, true},
			{Auto, Supervised, false},
			{Auto, Auto, true},
			{AutoEdits, Auto, true},
			{FullAccess, Auto, false},
			{Auto, "", false},
			{"bogus", FullAccess, false},
		}
		for _, c := range cases {
			gomega.Expect(Allowed(c.mode, c.ceiling)).To(gomega.Equal(c.want))
		}
	})

	ginkgo.It("clamps a more permissive mode to the ceiling", func() {
		gomega.Expect(Clamp(FullAccess, AutoEdits)).To(gomega.Equal(AutoEdits))
		gomega.Expect(Clamp(Supervised, Auto)).To(gomega.Equal(Supervised))
		gomega.Expect(Clamp(Auto, "")).To(gomega.Equal(Auto))
	})
})
