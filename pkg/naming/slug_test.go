package naming

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Slugs", func() {
	ginkgo.It("normalise paths, case and punctuation", func() {
		cases := map[string]string{
			"feature/abc":      "feature--abc",
			"bugfix/x y":       "bugfix--x-y",
			"release/1.2_test": "release--1.2_test",
			"Stack Name!":      "stack-name",
		}
		for in, want := range cases {
			Expect(Slug(in)).To(Equal(want))
		}
	})
})
