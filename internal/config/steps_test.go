package config

import (
	"encoding/json"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Setup steps", func() {
	ginkgo.It("use the command as a fallback label", func() {
		step := Step{Run: "cd admin/web && vp i"}
		Expect(step.Label()).To(Equal(step.Run))
	})

	ginkgo.It("preserve a list of steps on save and reload", func() {
		in := OverlayRepo{Repo: "api", Branch: "main", Pre: Steps{{Name: "build", Run: "vpr build"}, {Name: "seed", Run: "vpr seed"}}}
		b, err := json.Marshal(in)
		Expect(err).NotTo(HaveOccurred())
		var out OverlayRepo
		Expect(json.Unmarshal(b, &out)).To(Succeed())
		Expect(in).To(Equal(out))
	})
})
