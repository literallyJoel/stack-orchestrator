package workspace

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Fetching repositories", func() {
	ginkgo.It("records fetch time and continues past a failure", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		origin := filepath.Join(root, "origin.git")
		gittest.Run(t, root, "init", "-q", "--bare", "-b", "main", origin)
		good := filepath.Join(root, "good")
		gittest.Run(t, root, "clone", "-q", origin, good)
		broken := filepath.Join(root, "broken")
		gittest.Run(t, root, "clone", "-q", origin, broken)
		gittest.Run(t, broken, "remote", "set-url", "origin", filepath.Join(root, "gone.git")) // origin exists but cannot be fetched
		var fetcher Fetcher
		ctx := context.Background()

		if st := Inspect(ctx, Repo{Name: "good", Path: good}); st.FetchedAt != 0 {
			ginkgo.Fail(fmt.Sprintf("a repo never fetched should report 0, got %d", st.FetchedAt))
		}

		err := fetcher.FetchAll([]Repo{{Name: "broken", Path: broken}, {Name: "good", Path: good}}, false)(ctx, func(string) {})
		Expect(err).To(HaveOccurred(), "a failed fetch should be reported")
		if st := Inspect(ctx, Repo{Name: "good", Path: good}); st.FetchedAt == 0 {
			ginkgo.Fail("the repo after the failure should still have been fetched")
		}
	})

	ginkgo.It("distinguishes a configured origin from a tracked branch", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		gittest.Identity(t)
		root := t.TempDir()
		origin := gittest.NewRepo(t, root, "origin")
		gittest.Run(t, root, "clone", "-q", origin, "clone")
		repo := Repo{Name: "clone", Path: filepath.Join(root, "clone")}
		if st := Inspect(ctx, repo); st.Upstream != "origin/main" || st.UpstreamGone {
			ginkgo.Fail(fmt.Sprintf("tracking main: %+v", st))
		}
		gittest.Run(t, repo.Path, "switch", "--no-track", "-c", "local")
		if st := Inspect(ctx, repo); st.Error != "" || !st.HasRemote || st.Upstream != "" || st.UpstreamGone {
			ginkgo.Fail(fmt.Sprintf("local branch: %+v", st))
		}
	})

	ginkgo.It("skips repositories without an origin", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		origin := filepath.Join(root, "origin.git")
		gittest.Run(t, root, "init", "-q", "--bare", "-b", "main", origin)
		local := filepath.Join(root, "local")
		gittest.Run(t, root, "init", "-q", "-b", "main", local)
		var fetcher Fetcher
		ctx := context.Background()

		Expect(HasOrigin(ctx, local)).To(BeFalse(), "a repo with no remote should report none")
		if st := Inspect(ctx, Repo{Name: "local", Path: local}); st.HasRemote {
			ginkgo.Fail("the status should report no remote")
		}
		Expect(fetcher.FetchAll([]Repo{{Name: "local", Path: local}}, false)(ctx, func(string) {})).To(Succeed())
	})

	ginkgo.It("backs off automatically while allowing manual retries", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		origin := filepath.Join(root, "origin.git")
		gittest.Run(t, root, "init", "-q", "--bare", "-b", "main", origin)
		broken := filepath.Join(root, "broken")
		gittest.Run(t, root, "clone", "-q", origin, broken)
		gittest.Run(t, broken, "remote", "set-url", "origin", filepath.Join(root, "gone.git"))
		var fetcher Fetcher
		ctx := context.Background()
		repos := []Repo{{Name: "broken", Path: broken}}

		Expect(fetcher.FetchAll(repos, false)(ctx, func(string) {})).To(HaveOccurred(), "the first fetch should fail")
		Expect(fetcher.FetchAll(repos, true)(ctx, func(string) {})).To(Succeed())
		Expect(fetcher.FetchAll(repos, false)(ctx, func(string) {})).To(HaveOccurred(), "a manual fetch should still try, and fail again here")
		gittest.Run(t, broken, "remote", "set-url", "origin", origin)
		Expect(fetcher.FetchOrigin(broken)(ctx, func(string) {})).To(Succeed())
		gittest.Run(t, broken, "remote", "set-url", "origin", filepath.Join(root, "gone.git"))
		Expect(fetcher.FetchAll(repos, true)(ctx, func(string) {})).To(HaveOccurred(), "successful manual fetch did not clear automatic fetch backoff")
	})

	ginkgo.It("reports the linked checkout’s own fetch", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "main")
		linked := filepath.Join(root, "linked")
		gittest.Run(t, repo, "worktree", "add", "-b", "peer", linked)
		gittest.Run(t, linked, "fetch", repo, "main")
		Expect(Inspect(context.Background(), Repo{Path: linked}).FetchedAt).NotTo(BeNumerically("==", 0), "fetch in linked checkout did not set its fetch time")
	})

	ginkgo.It("omits credentials from the origin URL", func() {
		t := ginkgo.GinkgoTB()
		repo := filepath.Join(t.TempDir(), "repo")
		gittest.Run(t, filepath.Dir(repo), "init", "-q", "-b", "main", repo)
		ctx := context.Background()
		Expect(OriginURL(ctx, repo)).To(Equal(""))
		gittest.Run(t, repo, "remote", "add", "origin", "placeholder")
		for set, want := range map[string]string{
			"https://x-access-token:ghp_secret@github.com/acme/web.git": "https://github.com/acme/web.git",
			"https://example.org/web.git?token=secret#secret":           "https://example.org/web.git",
			"https://token:secret@example.org/web%gg":                   "",
			"ssh://git:secret@example.org:2222/acme/web.git":            "ssh://git@example.org:2222/acme/web.git",
			"git@github.com:acme/web.git":                               "git@github.com:acme/web.git",
		} {
			gittest.Run(t, repo, "remote", "set-url", "origin", set)
			Expect(OriginURL(ctx, repo)).To(Equal(want))
		}
	})
})
