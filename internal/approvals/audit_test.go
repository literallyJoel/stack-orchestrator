package approvals

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Approval history", func() {
	ginkgo.It("returns the newest entries first", func() {
		t := ginkgo.GinkgoTB()
		log := &AuditLog{Path: filepath.Join(t.TempDir(), "audit.jsonl")}
		for _, tool := range []string{"a", "b", "c"} {
			Expect(log.Append(AuditEntry{Time: time.Now(), Tool: tool})).To(Succeed())
		}
		f, err := os.OpenFile(log.Path, os.O_APPEND|os.O_WRONLY, 0)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.WriteString("not json\n")
		Expect(errors.Join(err, f.Close())).To(Succeed())
		got, err := log.Recent(2)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(2))
		Expect(got[0].Tool).To(Equal("c"))
		Expect(got[1].Tool).To(Equal("b"))
		if got, _ := (&AuditLog{Path: filepath.Join(t.TempDir(), "none")}).Recent(5); got == nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("a missing log should read as empty, got %v", got))
		}
	})

	ginkgo.It("reads long lines and skips malformed entries", func() {
		t := ginkgo.GinkgoTB()
		log := &AuditLog{Path: filepath.Join(t.TempDir(), "audit.jsonl")}
		for _, entry := range []AuditEntry{
			{Tool: "old"}, {Tool: "first"}, {Tool: "large", Summary: strings.Repeat("x", 100<<10)}, {Tool: "last"},
		} {
			Expect(log.Append(entry)).To(Succeed())
		}
		got, err := log.Recent(3)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(3))
		Expect(got[0].Tool).To(Equal("last"))
		Expect(got[1].Tool).To(Equal("large"))
		Expect(got[2].Tool).To(Equal("first"))

		// A tail of invalid rows and an unterminated final line may follow a valid record.
		data := `{"tool":"first"}` + "\n" + strings.Repeat("bad json\n", 5000) + `{"tool":"last"}`
		Expect(os.WriteFile(log.Path, []byte(data), 0o600)).To(Succeed())
		got, err = log.Recent(2)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(2))
		Expect(got[0].Tool).To(Equal("last"))
		Expect(got[1].Tool).To(Equal("first"))
	})
})
