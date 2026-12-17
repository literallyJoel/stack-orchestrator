package secret

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const plain = "hunter2"

var _ = ginkgo.Describe("Secret values", func() {
	ginkgo.It("stay hidden until explicitly revealed", func() {
		v := New(plain)

		var logged bytes.Buffer
		slog.New(slog.NewJSONHandler(&logged, nil)).Info("sign in", "token", v, slog.Any("group", map[string]any{"token": v}))
		text := slog.New(slog.NewTextHandler(&logged, nil))
		text.Info("sign in", "token", v)

		asJSON, err := json.Marshal(map[string]any{"token": v})
		Expect(err).NotTo(HaveOccurred())

		for name, got := range map[string]string{
			"slog":   logged.String(),
			"json":   string(asJSON),
			"%v":     fmt.Sprintf("%v", v),
			"%+v":    fmt.Sprintf("%+v", v),
			"%#v":    fmt.Sprintf("%#v", v),
			"%s":     fmt.Sprintf("%s", v),
			"%v ptr": fmt.Sprintf("%v", &v),
			"struct": fmt.Sprintf("%+v", struct{ Token Value }{v}),
		} {
			Expect(got).NotTo(ContainSubstring(plain))
			Expect(got).To(ContainSubstring("[hidden]"), "%s", name)
		}
		Expect(v.Reveal()).To(Equal(plain))
	})
})
