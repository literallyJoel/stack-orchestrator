package sysenv

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Environment variables", func() {
	ginkgo.It("accept only valid names", func() {
		for _, name := range []string{"SR_ROOT", "_x", "a1"} {
			Expect(ValidName(name)).To(BeTrue())
		}
		for _, name := range []string{"", "1A", "A-B", "A B", "A=B"} {
			Expect(ValidName(name)).To(BeFalse())
		}
	})
})
