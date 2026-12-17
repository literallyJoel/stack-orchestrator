package main

import (
	"errors"
	"fmt"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// shopCore plays a core where the stack shop has its repos api, on GitHub, and web.
func shopCore(current any) *fakeCore {
	return &fakeCore{handlers: map[string]func([]any) (any, error){
		"deploy.Status": reply(map[string]any{"current": current}),
		"repos.overview": reply([]repo{
			{Name: "api", DefaultBranch: "main", Origin: "git@github.com:acme/api.git"},
			{Name: "web", DefaultBranch: "trunk"},
		}),
		"repos.compare": func(args []any) (any, error) {
			if object(args)["repo"] == "web" {
				return nil, errors.New("web has no such commit")
			}
			return map[string]any{"totalCommits": 2}, nil
		},
	}}
}

var _ = ginkgo.Describe("Deployment comparisons", func() {
	ginkgo.It("compare the deployed commit with the selected ref", func(ctx ginkgo.SpecContext) {
		core := shopCore(map[string]any{"commits": map[string]string{"web": "bbb", "api": "aaa"}})
		s := &Service{core: core, forge: newGitHub()}

		got, err := s.DeployChanges(ctx, "shop", "v2")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HaveLen(2))
		Expect(got[0].Repo).To(Equal("api"))
		Expect(got[1].Repo).To(Equal("web"))
		if want := "https://github.com/acme/api/compare/aaa...v2"; got[0].CompareURL != want {
			ginkgo.Fail(fmt.Sprintf("compare URL = %q, want %q", got[0].CompareURL, want))
		}
		Expect(got[0].Error).To(Equal(""))
		Expect(got[1].Error).To(Equal("web has no such commit"))
		compared := core.called("repos.compare")
		Expect(compared).To(HaveLen(2))
		Expect(object(compared[0])["base"]).To(Equal("aaa"))
		Expect(object(compared[0])["head"]).To(Equal("v2"))
		Expect(object(compared[1])["base"]).To(Equal("bbb"))
	})

	ginkgo.It("default to each repository’s main branch when no ref is provided", func(ctx ginkgo.SpecContext) {
		core := shopCore(map[string]any{"commits": map[string]string{"api": "aaa", "web": "bbb"}})
		s := &Service{core: core, forge: newGitHub()}
		Expect(s.DeployChanges(ctx, "shop", "")).Error().NotTo(HaveOccurred())
		// api has an origin, which a merged pull request reaches first; web has none.
		compared := core.called("repos.compare")
		Expect(object(compared[0])["head"]).To(Equal("origin/main"))
		Expect(object(compared[1])["head"]).To(Equal("trunk"))
	})

	ginkgo.It("return no changes before the first rollout", func(ctx ginkgo.SpecContext) {
		core := shopCore(nil)
		s := &Service{core: core, forge: newGitHub()}
		got, err := s.DeployChanges(ctx, "shop", "v2")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).NotTo(BeNil())
		Expect(got).To(BeEmpty())
		Expect(len(core.called("repos.compare"))).To(BeNumerically("==", 0))
	})
})
