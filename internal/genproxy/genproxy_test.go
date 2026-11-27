package main

import (
	"bytes"
	"os"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Desktop bindings", func() {
	ginkgo.It("match the generated service proxies", func() {
		src, err := generate()
		Expect(err).NotTo(HaveOccurred())
		have, err := os.ReadFile("../desktop/proxies_gen.go")
		Expect(err).NotTo(HaveOccurred())
		Expect(bytes.Equal(src, have)).To(BeTrue(), "proxies_gen.go is out of date. Run go generate in the repository root")
	})
})
