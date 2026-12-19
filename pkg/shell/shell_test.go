package shell

import (
	"os/exec"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Shell quoting", func() {
	ginkgo.It("keeps each value in a single argument", func() {
		for _, value := range []string{"a b'c", `"$HOME" \ ;rm`, ""} {
			out, err := exec.Command("sh", "-c", "printf %s "+Quote(value)).Output()
			Expect(err).NotTo(HaveOccurred())
			Expect(string(out)).To(Equal(value))
		}
	})
})
