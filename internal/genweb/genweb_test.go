package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Browser bindings", func() {
	ginkgo.It("match the generated service modules", func() {
		want, err := generate("../..")
		Expect(err).NotTo(HaveOccurred())
		dir := filepath.Join("../..", modules)
		entries, err := os.ReadDir(dir)
		Expect(err).NotTo(HaveOccurred())
		have := map[string][]byte{}
		for _, e := range entries {
			if have[e.Name()], err = os.ReadFile(filepath.Join(dir, e.Name())); err != nil {
				ginkgo.Fail(fmt.Sprint(err))
			}
		}
		if !maps.EqualFunc(want, have, func(a, b []byte) bool { return string(a) == string(b) }) {
			ginkgo.Fail(fmt.Sprintf("%s is out of date. Run go generate in the repository root", modules))
		}
	})
})
