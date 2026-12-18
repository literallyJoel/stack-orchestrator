package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Git remotes", func() {
	ginkgo.It("match SSH and HTTPS forms of the same repository", func() {
		same := [][2]string{
			{"git@github.com:Acme/API.git", "https://github.com/acme/api"},
			{"ssh://git@github.com:22/acme/api.git", "https://user@github.com/acme/api.git/"},
			{"gh.internal:acme/api", "ssh://gh.internal/acme/api.git"},
			{"file:///srv/git/api.git", "/srv/git/api"},
		}
		for _, pair := range same {
			if key := RemoteKey(pair[0]); key == "" || key != RemoteKey(pair[1]) {
				ginkgo.Fail(fmt.Sprintf("%s and %s should be the same repo", pair[0], pair[1]))
			}
		}
		different := [][2]string{
			{"git@github.com:acme/api.git", "git@github.com:acme/api-gateway.git"},
			{"git@github.com:acme/api.git", "git@gitlab.com:acme/api.git"},
			{"", ""},
		}
		for _, pair := range different {
			if key := RemoteKey(pair[0]); key != "" && key == RemoteKey(pair[1]) {
				ginkgo.Fail(fmt.Sprintf("%q and %q should not match", pair[0], pair[1]))
			}
		}
	})

	ginkgo.It("derive the clone folder from the repository name", func() {
		for remote, want := range map[string]string{
			"git@github.com:acme/api.git":  "api",
			"https://github.com/acme/web/": "web",
			"gh.internal:billing":          "billing",
			"file:///srv/git/worker.git":   "worker",
		} {
			Expect(CloneFolder(remote)).To(Equal(want))
		}
		Expect(CloneFolder("https://github.com/acme/..")).Error().To(HaveOccurred(), "a URL that names no usable folder should be refused")
	})

	ginkgo.It("check branches and clone from a real remote", func() {
		t := ginkgo.GinkgoTB()
		ctx := context.Background()
		remotes := t.TempDir()
		source := gittest.NewRepo(t, remotes, "api")
		gittest.Run(t, source, "branch", "feature")
		root := t.TempDir()

		if ok, err := RemoteHasBranch(ctx, source, "feature"); err != nil || !ok {
			ginkgo.Fail(fmt.Sprintf("the remote has feature: %v, %v", ok, err))
		}
		if ok, err := RemoteHasBranch(ctx, source, "missing"); err != nil || ok {
			ginkgo.Fail(fmt.Sprintf("a missing branch is reported without an error: %v, %v", ok, err))
		}
		Expect(RemoteHasBranch(ctx, filepath.Join(remotes, "gone"), "feature")).Error().To(HaveOccurred(), "a remote git cannot reach should be an error")

		clone, err := Clone(root, source, "api")
		Expect(err).NotTo(HaveOccurred())
		Expect(clone(ctx, func(string) {})).To(Succeed())
		if got := OriginURL(ctx, RepoPath(root, "api")); RemoteKey(got) != RemoteKey(source) {
			ginkgo.Fail(fmt.Sprintf("the clone's origin is %q, want %q", got, source))
		}
		Expect(BranchSource(ctx, RepoPath(root, "api"), "feature")).To(Equal("origin"))
		Expect(BranchSource(ctx, RepoPath(root, "api"), "main")).To(Equal("local"))

		Expect(Clone(root, source, "api")).Error().To(HaveOccurred(), "cloning over an existing folder should be refused before it starts")
		Expect(Clone(root, "--upload-pack=touch /tmp/x", "x")).Error().To(HaveOccurred(), "a URL git would read as an option should be refused")
		failed, err := Clone(root, filepath.Join(remotes, "gone"), "gone")
		Expect(err).NotTo(HaveOccurred())
		if err := failed(ctx, func(string) {}); err == nil || !strings.Contains(err.Error(), "Check that git can reach it") {
			ginkgo.Fail(fmt.Sprintf("a clone that fails should say to check access, got %v", err))
		}
	})
})
