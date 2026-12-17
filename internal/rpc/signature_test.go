package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("RPC signatures", func() {
	ginkgo.It("describe wire arguments", func(specCtx ginkgo.SpecContext) {
		s := NewServer(nil)
		type key struct{}
		ctx := context.WithValue(specCtx, key{}, "caller")
		s.Handle("greet", func(ctx context.Context, n int) (string, error) {
			if n != 5 {
				return "", errors.New("incorrect argument")
			}
			return ctx.Value(key{}).(string), nil
		})
		sig, ok := s.Signature("greet")
		Expect(ok).To(BeTrue())
		Expect(sig.Params).To(HaveLen(1))
		Expect(sig.Params[0].Kind()).To(Equal(reflect.Int))
		Expect(sig.Result).To(Equal(reflect.TypeFor[string]()))
		got, err := s.Call(ctx, "greet", []json.RawMessage{json.RawMessage("5")})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal("\"caller\""))
		Expect(s.Call(ctx, "greet", nil)).Error().To(HaveOccurred(), "missing parameter accepted")
		s.Handle("save", func(context.Context) error { return nil })
		if sig, ok := s.Signature("save"); !ok || len(sig.Params) != 0 || sig.Result != nil {
			ginkgo.Fail(fmt.Sprintf("save: %+v", sig))
		}
		if got, err := s.Call(ctx, "save", nil); err != nil || string(got) != "null" {
			ginkgo.Fail(fmt.Sprintf("save returned %s, %v", got, err))
		}
	})
})
