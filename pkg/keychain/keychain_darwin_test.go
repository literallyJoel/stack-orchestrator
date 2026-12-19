//go:build integration

package keychain

import (
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Login Keychain", func() {
	// This test writes to the login Keychain. Use a fresh service for each run.
	ginkgo.It("stores, updates and deletes secrets without changing their contents", func() {
		service := "Stack Orchestrator Test " + rand.Text()
		const account = "deployment"
		Expect(Load(service, account)).Error().To(MatchError(ErrNotFound))
		ginkgo.DeferCleanup(func() {
			if err := Delete(service, account); err != nil && !errors.Is(err, ErrNotFound) {
				ginkgo.Fail(fmt.Sprint(err))
			}
		})
		for _, value := range []string{
			"first value", "updated\nwith newline\n", "0x4142", "4142",
			"京都", "café", `  {"path":"C:\\tmp"}  `, `"quoted"`,
		} {
			Expect(Save(service, account, value)).To(Succeed())
			Expect(Load(service, account)).To(Equal(value))
		}
		Expect(Delete(service, account)).To(Succeed())
		Expect(Load(service, account)).Error().To(MatchError(ErrNotFound))
	})
})
