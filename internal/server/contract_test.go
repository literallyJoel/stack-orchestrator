package server

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Server contract", func() {
	ginkgo.It("covers method names and JSON shapes", func() {
		s := New("", nil)
		described := s.RPC.Describe()
		for _, want := range []string{
			"OverlayService.Use(string,){",
			"SettingsService.Get(){",
			"previousOverlayId:*string;",
		} {
			Expect(described).To(ContainSubstring(want))
		}
		Expect(s.Contract()).To(Equal(New("", nil).Contract()))
		Expect(s.Contract()).To(HaveLen(16))
	})
})
