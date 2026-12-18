package handoff

import (
	"context"
	"errors"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func fake(label string, err error, sent *[]string) attempt {
	return attempt{label: label, run: func(_ context.Context, _ func(string), message string) error {
		*sent = append(*sent, label+": "+message)
		return err
	}}
}

var _ = ginkgo.Describe("Handoff attempts", func() {
	ginkgo.It("fall back until an attempt succeeds", func() {
		var sent []string
		err := run(context.Background(), func(string) {}, "Do it.", []attempt{
			fake("first", errors.New("refused"), &sent),
			fake("second", nil, &sent),
			fake("third", nil, &sent),
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(sent).To(HaveLen(2))
		for _, msg := range sent {
			for _, want := range []string{"Do it.", "Do not push", "do not create or update pull requests", "Do not change git remotes"} {
				Expect(msg).To(ContainSubstring(want))
			}
		}
		Expect(sent[0]).NotTo(ContainSubstring("earlier attempt"))
		Expect(sent[1]).To(ContainSubstring("An earlier attempt with first stopped"))
	})

	ginkgo.It("stop on user cancellation", func() {
		var sent []string
		err := run(context.Background(), func(string) {}, "Do it.", []attempt{
			fake("first", errStopped, &sent),
			fake("second", nil, &sent),
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(sent).To(HaveLen(1))
	})

	ginkgo.It("stop if a previous attempt may still be running", func() {
		var sent []string
		lost := errors.New("lost contact after the launch")
		err := run(context.Background(), func(string) {}, "Do it.", []attempt{
			fake("first", unconfirmedRun{lost}, &sent),
			fake("second", nil, &sent),
		})
		Expect(err).To(MatchError(lost))
		Expect(sent).To(HaveLen(1))
	})

	ginkgo.It("report failure when all attempts fail", func() {
		var sent []string
		err := run(context.Background(), func(string) {}, "Do it.", []attempt{
			fake("first", errors.New("a"), &sent),
			fake("second", errors.New("b"), &sent),
		})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("first, second"))
	})
})
