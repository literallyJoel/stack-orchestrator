package approvals

import (
	"strings"
	"unicode/utf8"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Approval summaries", func() {
	ginkgo.It("omit secrets", func() {
		s := Summarise(map[string]any{
			"id":     "overlay-a",
			"env":    map[string]any{"DB_PASSWORD": "hunter2", "PORT": "8080"},
			"token":  "abc123",
			"config": []any{map[string]any{"apiKey": "nested-key", "env": map[string]any{"USER": "nested-env"}}},
		})
		for _, leaked := range []string{"hunter2", "8080", "abc123", "nested-key", "nested-env"} {
			Expect(s).NotTo(ContainSubstring(leaked))
		}
		Expect(s).To(ContainSubstring("DB_PASSWORD"))
		Expect(s).To(ContainSubstring("[redacted]"))
	})

	ginkgo.It("truncate long names on character boundaries", func() {
		s := Summarise(map[string]any{"name": strings.Repeat("🍋", 256)})
		Expect(utf8.ValidString(s)).To(BeTrue())
		Expect(s).To(HaveSuffix("…"))
		Expect(s).NotTo(ContainSubstring("�"))
	})
})
