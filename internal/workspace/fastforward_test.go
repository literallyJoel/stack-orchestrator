package workspace

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Fast-forward checks", func() {
	ginkgo.It("report conditions that block an update", func() {
		cases := []struct {
			name string
			st   CheckoutState
			want bool // true when an update must be refused
		}{
			{"behind and clean", CheckoutState{Branch: "main", Behind: 3}, false},
			{"not behind", CheckoutState{Branch: "main"}, true},
			{"uncommitted changes", CheckoutState{Branch: "main", Behind: 1, Changed: 2}, true},
			{"diverged", CheckoutState{Branch: "main", Ahead: 1, Behind: 1}, true},
			{"detached", CheckoutState{Branch: "", Behind: 1}, true},
		}
		Expect(FastForwardBlocker(RepoStatus{Error: "boom"}, false)).NotTo(BeEmpty(), "an unreadable checkout should block updates")
		for _, c := range cases {
			reason := FastForwardBlocker(RepoStatus{CheckoutState: c.st}, false)
			Expect((reason != "")).To(Equal(c.want))
		}
	})

	ginkgo.It("allow dirty checkouts when stashing", func() {
		st := RepoStatus{CheckoutState: CheckoutState{Branch: "main", Behind: 1, Changed: 2}}
		Expect(FastForwardBlocker(st, true)).To(Equal(""))
		st.Conflicted = 1
		Expect(FastForwardBlocker(st, true)).NotTo(BeEmpty(), "unmerged files cannot be stashed")
	})
})
