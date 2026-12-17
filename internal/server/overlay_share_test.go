package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func bareRemote(t testing.TB, dir, name string, branches ...string) string {
	t.Helper()
	source := gittest.NewRepo(t, t.TempDir(), name)
	for _, b := range branches {
		gittest.Run(t, source, "branch", b)
	}
	bare := filepath.Join(dir, name+".git")
	gittest.Run(t, dir, "clone", "-q", "--bare", source, bare)
	return bare
}

func sharedRepoText(t testing.TB, origin, repo, branch string) string {
	t.Helper()
	text, err := config.ShareOverlay(config.Overlay{
		ID: "review", Repos: []config.OverlayRepo{{Repo: repo, Branch: branch}},
	}, map[string]string{repo: origin}, false)
	Expect(err).NotTo(HaveOccurred())
	return text
}

var _ = ginkgo.Describe("Shared overlay import", func() {
	ginkgo.It("imports an overlay into another workspace", func() {
		t := ginkgo.GinkgoTB()
		remotes := t.TempDir()
		api := bareRemote(t, remotes, "api", "feat/x")
		web := bareRemote(t, remotes, "web")

		sharer, sharerRoot := fakeWorkspace(t, config.Overlay{
			ID:  "checkout",
			Env: map[string]string{"TOKEN": "private-value"},
			Repos: []config.OverlayRepo{
				{Repo: "api", Branch: "feat/x", Pre: config.Steps{{Name: "Install", Run: "npm ci"}}},
				{Repo: "frontend", Branch: "feat/x"},
				{Repo: "notes", Branch: "feat/x"},
			},
		})
		gittest.Run(t, sharerRoot, "clone", "-q", api, "api")
		gittest.Run(t, sharerRoot, "clone", "-q", web, "frontend")
		gittest.Run(t, gittest.NewRepo(t, sharerRoot, "notes"), "branch", "feat/x")

		d, root := fakeWorkspace(t)
		gittest.Run(t, root, "clone", "-q", web, "web")
		gittest.Run(t, gittest.NewRepo(t, root, "notes"), "branch", "feat/x")
		// The branch reaches origin after this workspace last fetched.
		frontend := filepath.Join(sharerRoot, "frontend")
		gittest.Run(t, frontend, "branch", "feat/x")
		gittest.Run(t, frontend, "push", "-q", "origin", "feat/x")

		share, err := (&OverlayService{d: sharer}).Share("checkout", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(share.Text).NotTo(ContainSubstring("private-value"))
		Expect(share.Text).NotTo(ContainSubstring(sharerRoot))
		Expect(share.Text).NotTo(ContainSubstring("npm ci"))
		Expect(share.NoOrigin).To(Equal([]string{"notes"}))
		withSteps, err := (&OverlayService{d: sharer}).Share("checkout", true)
		Expect(err).NotTo(HaveOccurred())

		overlays := &OverlayService{d: d}
		preview, err := overlays.PreviewImport(withSteps.Text)
		Expect(err).NotTo(HaveOccurred())
		type match struct{ repo, by, source, clone, problem string }
		got := map[string]match{}
		for _, r := range preview.Repos {
			got[r.SharedAs] = match{r.Repo, r.MatchedBy, r.BranchSource, r.CloneFolder, r.CloneProblem}
		}
		want := map[string]match{
			"api":      {clone: "api"},
			"frontend": {repo: "web", by: "origin"},
			"notes":    {repo: "notes", by: "name", source: "local"},
		}
		Expect(got).To(Equal(want))
		Expect(preview.Name).To(Equal("checkout"))
		Expect(preview.FreeName).To(Equal("checkout"))

		Expect(overlays.Import(withSteps.Text, "checkout", false, false)).Error().To(MatchError(ContainSubstring("Clone it first")))
		info, err := (&WorkspaceService{d: d}).Clone(preview.Repos[0].Origin)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		preview, err = overlays.PreviewImport(withSteps.Text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos[0].Repo).To(Equal("api"))
		Expect(preview.Repos[0].MatchedBy).To(Equal("origin"))

		info, err = overlays.Import(withSteps.Text, "checkout", false, false)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		imported, err := set.FindOverlay("checkout")
		Expect(err).NotTo(HaveOccurred())
		wantRepos := []config.OverlayRepo{{Repo: "api", Branch: "feat/x"}, {Repo: "web", Branch: "feat/x"}, {Repo: "notes", Branch: "feat/x"}}
		Expect(imported.Repos).To(Equal(wantRepos))
		Expect(imported.Env).To(BeNil())

		preview, err = overlays.PreviewImport(withSteps.Text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Same).To(BeTrue())
		Expect(preview.FreeName).To(Equal("checkout-2"))
		Expect(preview.Repos[1].BranchSource).To(Equal("origin"))
		info, err = overlays.Import(withSteps.Text, preview.FreeName, true, false)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, err = config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		if again, ok := set.LookupOverlay("checkout-2"); !ok || len(again.Repos) != 3 || len(again.Repos[0].Pre) != 1 || again.Repos[0].Pre[0].Run != "npm ci" {
			ginkgo.Fail(fmt.Sprintf("accepted steps should be kept: %+v", again))
		}
	})

	ginkgo.It("stops when the branch is missing from the origin", func() {
		t := ginkgo.GinkgoTB()
		remotes := t.TempDir()
		web := bareRemote(t, remotes, "web")
		d, root := fakeWorkspace(t)
		gittest.Run(t, root, "clone", "-q", web, "web")
		text := sharedRepoText(t, web, "web", "never-pushed")

		info, err := (&OverlayService{d: d}).Import(text, "review", false, false)
		done := waitJob(t, d, info, err)
		Expect(done.Status).To(Equal(jobs.Failed))
		Expect(done.Error).To(ContainSubstring("Ask whoever shared the overlay to push it"))
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.Overlays).To(BeEmpty())
	})

	ginkgo.It("prefers the origin and rechecks after preview", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		gittest.NewRepo(t, root, "api")
		local := gittest.NewRepo(t, root, "backend")
		gittest.Run(t, local, "remote", "add", "origin", "git@example.org:owner/api.git")
		text := sharedRepoText(t, "https://example.org/owner/api", "api", "main")
		service := &OverlayService{d: d}
		preview, err := service.PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos[0].Repo).To(Equal("backend"))
		Expect(preview.Repos[0].MatchedBy).To(Equal("origin"))

		gittest.Run(t, local, "remote", "remove", "origin")
		gittest.Run(t, filepath.Join(root, "api"), "remote", "add", "origin", "git@example.org:other/api.git")
		Expect(service.Import(text, "review", false, false)).Error().To(MatchError(ContainSubstring("no repo matching")))
		preview, err = service.PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos[0].Repo).To(Equal(""))
		Expect(preview.Repos[0].CloneProblem).To(ContainSubstring("already"))
	})

	ginkgo.It("matches identical branch sets in any order", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t, config.Overlay{ID: "review", Repos: []config.OverlayRepo{
			{Repo: "web", Branch: "main"}, {Repo: "api", Branch: "feature"},
		}})
		gittest.NewRepo(t, root, "web")
		gittest.Run(t, gittest.NewRepo(t, root, "api"), "branch", "feature")
		service := &OverlayService{d: d}
		for branch, same := range map[string]bool{"feature": true, "main": false} {
			text, err := config.ShareOverlay(config.Overlay{ID: "review", Repos: []config.OverlayRepo{
				{Repo: "api", Branch: branch}, {Repo: "web", Branch: "main"},
			}}, nil, false)
			Expect(err).NotTo(HaveOccurred())
			preview, err := service.PreviewImport(text)
			Expect(err).NotTo(HaveOccurred())
			Expect(preview.Same).To(Equal(same))
		}
	})

	ginkgo.It("prevents aliases from targeting the same worktree twice", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t, config.Overlay{ID: "review", Repos: []config.OverlayRepo{
			{Repo: "api", Branch: "main"}, {Repo: "web", Branch: "main"},
		}})
		local := gittest.NewRepo(t, root, "api")
		gittest.Run(t, local, "remote", "add", "origin", "git@example.org:owner/api.git")
		text := `{"stackOrchestratorOverlay":1,"name":"review","repos":[
		{"repo":"api","branch":"main"},
		{"origin":"https://example.org/owner/api","repo":"backend","branch":"main"}
	]}`
		service := &OverlayService{d: d}
		Expect(service.PreviewImport(text)).Error().To(MatchError(ContainSubstring("api")))
		Expect(service.Import(text, "copy", false, false)).Error().To(MatchError(ContainSubstring("api")))
	})

	ginkgo.It("rechecks the clone destination and reports failures", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		service := &OverlayService{d: d}
		workspace := &WorkspaceService{d: d}
		remote := bareRemote(t, t.TempDir(), "api")
		text := sharedRepoText(t, remote, "backend", "main")
		preview, err := service.PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos[0].RemoteHasBranch).To(BeTrue())
		Expect(os.Symlink("missing", filepath.Join(root, "api"))).To(Succeed())
		Expect(workspace.Clone(remote)).Error().To(MatchError(ContainSubstring("already")))

		// A component longer than the filesystem permits makes Lstat fail even as root.
		long := strings.Repeat("x", 4096)
		remote = filepath.Join(t.TempDir(), long+".git")
		preview, err = service.PreviewImport(sharedRepoText(t, remote, "other", "main"))
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos[0].CloneProblem).To(ContainSubstring("destination"))
		Expect(workspace.Clone(remote)).Error().To(MatchError(ContainSubstring("destination")))
	})

	ginkgo.It("rechecks the branch before saving and applying", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		api := gittest.NewRepo(t, root, "api")
		gittest.Run(t, api, "branch", "feature")
		s := &OverlayService{d: d}
		text := sharedRepoText(t, "", "api", "feature")
		review, err := s.PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(review.Repos[0].ApplyProblem).To(Equal(""))

		info, err := s.Import(text, "first", false, true)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		info, err = s.Import(text, review.FreeName, false, true)
		if done := waitJob(t, d, info, err); done.Status != jobs.Failed || !strings.Contains(done.Error, "first") {
			ginkgo.Fail(fmt.Sprintf("expected the existing overlay to block activation: %+v", done))
		}
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(set.ActiveOverlayID).To(Equal("first"))
		Expect(set.Overlays).To(HaveLen(1))
		review, err = s.PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(review.Repos[0].ApplyProblem).To(ContainSubstring("first"))
		info, err = s.Import(text, review.FreeName, false, false)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
	})

	ginkgo.It("allows default branch snapshots and rejects duplicate feature checkouts", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		api := gittest.NewRepo(t, root, "api")
		s := &OverlayService{d: d}
		review, err := s.PreviewImport(sharedRepoText(t, "", "api", "main"))
		Expect(err).NotTo(HaveOccurred())
		Expect(review.Repos[0].ApplyProblem).To(Equal(""))
		gittest.Run(t, api, "switch", "-c", "feature")
		review, err = s.PreviewImport(sharedRepoText(t, "", "api", "feature"))
		Expect(err).NotTo(HaveOccurred())
		Expect(review.Repos[0].ApplyProblem).To(ContainSubstring("main checkout"))
	})

	ginkgo.It("skips declined commands when applying", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		gittest.Run(t, gittest.NewRepo(t, root, "api"), "branch", "feature")
		text := `{"stackOrchestratorOverlay":1,"name":"review","repos":[{
		"repo":"api","branch":"feature","pre":[{"run":"exit 1"}],"post":[{"run":"exit 2"}]
	}]}`
		info, err := (&OverlayService{d: d}).Import(text, "review", false, true)
		Expect(waitJob(t, d, info, err).Status).To(Equal(jobs.Succeeded))
		set, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		saved, err := set.FindOverlay("review")
		Expect(err).NotTo(HaveOccurred())
		Expect(set.ActiveOverlayID).To(Equal("review"))
		Expect(saved.Repos).To(HaveLen(1))
		Expect(len(saved.Repos[0].Pre) + len(saved.Repos[0].Post)).To(BeNumerically("==", 0))
	})

	ginkgo.It("selects the first clone in folder order", func() {
		t := ginkgo.GinkgoTB()
		d, root := fakeWorkspace(t)
		for _, name := range []string{"second", "first"} {
			local := gittest.NewRepo(t, root, name)
			gittest.Run(t, local, "remote", "add", "origin", "git@example.org:owner/api.git")
		}
		text := sharedRepoText(t, "https://example.org/owner/api", "second", "main")
		preview, err := (&OverlayService{d: d}).PreviewImport(text)
		Expect(err).NotTo(HaveOccurred())
		Expect(preview.Repos).To(HaveLen(1))
		Expect(preview.Repos[0].Repo).To(Equal("first"))
		Expect(preview.Repos[0].MatchedBy).To(Equal("origin"))
	})
})
