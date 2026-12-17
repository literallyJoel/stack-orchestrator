package chunk

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Plugin UI chunks", func() {
	ginkgo.It("require a hexadecimal SHA-256 name", func() {
		sum := sha256.Sum256([]byte("code"))
		hash := hex.EncodeToString(sum[:])
		Expect(Resolve(map[string]string{"view.js": hash}, "view.js")).To(Equal(hash))
		Expect(Resolve(nil, "absent.js")).Error().To(MatchError(fs.ErrNotExist))
		for _, bad := range []string{"", "../etc/passwd", "abcd", hex.EncodeToString(sum[:]) + "00"} {
			if _, err := Resolve(map[string]string{"view.js": bad}, "view.js"); err == nil || errors.Is(err, fs.ErrNotExist) {
				ginkgo.Fail(fmt.Sprintf("%q was accepted", bad))
			}
		}
	})

	ginkgo.It("must match their content hash", func() {
		sum := sha256.Sum256([]byte("code"))
		hash := hex.EncodeToString(sum[:])
		Expect(Verify(hash, []byte("code"))).To(Succeed())
		Expect(Verify(hash, []byte("other"))).NotTo(BeNil(), "changed data was accepted")
	})
})
