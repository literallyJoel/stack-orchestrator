package workspace

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Fast-forward checks", func() {
	ginkgo.It("report conditions that block an update", func() {
		cases := []struct {
			name string
			st   RepoStatus
			want bool // true when an update must be refused
		}{
			{"behind and clean", RepoStatus{Branch: "main", Behind: 3}, false},
			{"not behind", RepoStatus{Branch: "main"}, true},
			{"uncommitted changes", RepoStatus{Branch: "main", Behind: 1, Changed: 2}, true},
			{"diverged", RepoStatus{Branch: "main", Ahead: 1, Behind: 1}, true},
			{"detached", RepoStatus{Branch: "", Behind: 1}, true},
			{"unreadable", RepoStatus{Error: "boom"}, true},
		}
		for _, c := range cases {
			Expect(FastForwardBlocker(c.st, false) != "").To(Equal(c.want))
		}
	})

	ginkgo.It("allow dirty checkouts when stashing", func() {
		st := RepoStatus{Branch: "main", Behind: 1, Changed: 2}
		Expect(FastForwardBlocker(st, true)).To(Equal(""))
	})
})
