package t3

import (
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("T3 thread links", func() {
	ginkgo.It("parse Markdown links and reject invalid targets", func() {
		ref, ok := ParseThreadLink("[Fix login](t3-thread://v2/env-1/thread_2)")
		Expect(ok).To(BeTrue())
		Expect(ref).To(Equal((ThreadRef{EnvironmentID: "env-1", ThreadID: "thread_2"})))
		Expect(ThreadURL("http://127.0.0.1:3773/", ref)).To(Equal("http://127.0.0.1:3773/threads/env-1/thread_2"))
		for _, bad := range []string{"", "thread_2", "t3-thread://v1/env/thread", "https://example.com/threads/a/b"} {
			if _, ok := ParseThreadLink(bad); ok {
				ginkgo.Fail(fmt.Sprintf("%q was accepted", bad))
			}
		}
	})
})
