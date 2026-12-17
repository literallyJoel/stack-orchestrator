package t3

import (
	"fmt"

	"github.com/onsi/ginkgo/v2"
)

var _ = ginkgo.Describe("T3 project selection", func() {
	ginkgo.It("matches the repository or its closest containing project", func() {
		projects := []Project{
			{ID: "workspace", WorkspaceRoot: "/Users/me/sr"},
			{ID: "same", WorkspaceRoot: "/Users/me/sr/handoff-test/"},
			{ID: "other", WorkspaceRoot: "/elsewhere"},
		}
		cases := map[string]string{
			"/Users/me/sr/handoff-test":    "same",
			"/Users/me/sr/some-other-repo": "workspace",
			"/nowhere/repo":                "",
		}
		for path, want := range cases {
			p, ok := ProjectFor(projects, path)
			if got := p.ID; got != want || ok != (want != "") {
				ginkgo.Fail(fmt.Sprintf("ProjectFor(%q) = %q, %v, want %q", path, got, ok, want))
			}
		}
		if _, ok := ProjectFor([]Project{{ID: "x", WorkspaceRoot: "/Users/me/sr/handoff"}}, "/Users/me/sr/handoff-test"); ok {
			ginkgo.Fail("a folder that only shares a name prefix must not match")
		}
	})
})
