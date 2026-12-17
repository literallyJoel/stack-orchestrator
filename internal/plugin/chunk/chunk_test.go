package chunk

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Plugin UI chunks", func() {
	ginkgo.It("require a hexadecimal SHA-256 name", func() {
		sum := sha256.Sum256([]byte("code"))
		Expect(CheckHash(hex.EncodeToString(sum[:]))).To(Succeed())
		for _, bad := range []string{"", "../etc/passwd", "abcd", hex.EncodeToString(sum[:]) + "00"} {
			Expect(CheckHash(bad)).NotTo(BeNil())
		}
	})

	ginkgo.It("must match their content hash", func() {
		sum := sha256.Sum256([]byte("code"))
		hash := hex.EncodeToString(sum[:])
		Expect(Verify(hash, []byte("code"))).To(Succeed())
		Expect(Verify(hash, []byte("other"))).NotTo(BeNil(), "changed data was accepted")
	})
})
