package t3

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("T3 CLI", func() {
	ginkgo.It("reads the sign-in code from CLI output", func() {
		c, err := parseSignInCode([]byte(`{"id":"abc","credential":"secret-code","label":"x","scopes":["orchestration:read"],"expiresAt":"2026-11-21T21:53:36.166Z"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(c.ID).To(Equal("abc"))
		Expect(c.Credential).To(Equal("secret-code"))
		Expect(c.ExpiresAt.IsZero()).To(BeFalse())
	})

	ginkgo.It("rejects output without a sign-in code", func() {
		Expect(parseSignInCode([]byte(`{"id":"abc"}`))).Error().To(HaveOccurred(), "expected an error for output with no credential")
		Expect(parseSignInCode([]byte(`not json`))).Error().To(HaveOccurred(), "expected an error for output that is not JSON")
	})
})
