package server

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	pluginstore "github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// gitPluginServer is a server for a workspace with repos a and b, and an
// overlay, ov, whose worktrees have each repo's feature branch, with the git
// plugin running. a's origin is on GitHub, b has none.
func gitPluginServer(t testing.TB) (root string, srv *Server) {
	t.Helper()
	gittest.Identity(t)
	root, app := t.TempDir(), shortDir(t)
	for _, name := range []string{"a", "b"} {
		repo := gittest.NewRepo(t, root, name)
		gittest.Run(t, repo, "worktree", "add", "-q", "-b", "feature", overlay.WorktreePath(root, "ov", name))
	}
	gittest.Run(t, workspace.RepoPath(root, "a"), "remote", "add", "origin", "git@github.com:acme/a.git")
	Expect(config.WriteWorkspace(app, root)).To(Succeed())
	Expect(config.UpdateSettings(root, func(set *config.Settings) error {
		set.PutOverlay(config.Overlay{ID: "ov", Repos: []config.OverlayRepo{{Repo: "a", Branch: "feature"}, {Repo: "b", Branch: "feature"}}})
		return nil
	})).To(Succeed())
	srv = New(app, nil)
	t.Cleanup(srv.Stop)
	installBuiltPluginOn(t, &PluginService{d: srv.Deps, store: pluginstore.Open(app), host: srv.plugins, settings: srv.pluginSettings}, "git")
	return root, srv
}

// callPluginWith calls a plugin's method with one argument of any type.
func callPluginWith(t testing.TB, srv *Server, method string, arg any) (json.RawMessage, error) {
	t.Helper()
	raw, err := json.Marshal(arg)
	Expect(err).NotTo(HaveOccurred())
	return srv.plugins.Call(t.Context(), method, []json.RawMessage{raw})
}

var _ = ginkgo.Describe("Git plugin", func() {
	ginkgo.It("creates a branch set in every repository or none", func() {
		t := ginkgo.GinkgoTB()
		root, srv := gitPluginServer(t)
		a, b := workspace.RepoPath(root, "a"), workspace.RepoPath(root, "b")
		set := map[string]any{"branch": "feat/login", "repos": []string{"a", "b"}}

		// It returns once the core's job has created the branches.
		Expect(callPluginWith(t, srv, "git.CreateBranchSet", set)).Error().NotTo(HaveOccurred())
		for _, repo := range []string{a, b} {
			Expect(gittest.Run(t, repo, "rev-parse", "feat/login")).To(Equal(gittest.Run(t, repo, "rev-parse", "main")))
		}

		// It can start an overlay of the new branches straight away. Switching
		// to one needs a stack, which this workspace lacks, so the overlay is
		// created and the error says so.
		_, err := callPluginWith(t, srv, "git.CreateBranchSet", map[string]any{"branch": "feat/admin", "repos": []string{"a"}, "start": "overlay"})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("created the branches and overlay feat--admin, but could not switch to it"))
		_, settings, err := srv.Deps.settings()
		Expect(err).NotTo(HaveOccurred())
		if o, ok := settings.LookupOverlay("feat--admin"); !ok || len(o.Repos) != 1 || o.Repos[0].Repo != "a" || o.Repos[0].Branch != "feat/admin" {
			ginkgo.Fail(fmt.Sprintf("feat--admin should have a's feat/admin: %+v", o))
		}

		gittest.Run(t, a, "branch", "feat/signup")
		_, err = callPluginWith(t, srv, "git.CreateBranchSet", map[string]any{"branch": "feat/signup", "repos": []string{"a", "b"}})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("feat/signup"))
		Expect(gittest.Run(t, b, "branch", "--list", "feat/signup")).To(Equal(""), "b should not get the branch when a's was refused")
	})

	ginkgo.It("includes a GitHub comparison link for overlay changes", func() {
		t := ginkgo.GinkgoTB()
		root, srv := gitPluginServer(t)
		gittest.Commit(t, overlay.WorktreePath(root, "ov", "a"), "login", "x")

		raw, err := callPlugin(t, srv, "git.Changes", "ov")
		Expect(err).NotTo(HaveOccurred())
		var changes []struct {
			Repo       string `json:"repo"`
			Comparison struct {
				TotalCommits int `json:"totalCommits"`
				Files        []struct {
					Path string `json:"path"`
				} `json:"files"`
			} `json:"comparison"`
			CompareURL string `json:"compareUrl"`
			Error      string `json:"error"`
		}
		Expect(json.Unmarshal(raw, &changes)).To(Succeed())
		Expect(changes).To(HaveLen(2))
		if a := changes[0]; a.Repo != "a" || a.Error != "" || a.Comparison.TotalCommits != 1 || len(a.Comparison.Files) != 1 || a.Comparison.Files[0].Path != "login" ||
			a.CompareURL != "https://github.com/acme/a/compare/main...feature" {
			ginkgo.Fail(fmt.Sprintf("a: %+v", a))
		}
		if b := changes[1]; b.Repo != "b" || b.Error != "" || b.Comparison.TotalCommits != 0 || b.CompareURL != "" {
			ginkgo.Fail(fmt.Sprintf("b, which has no origin: %+v", b))
		}

		Expect(callPlugin(t, srv, "git.Changes", "missing")).Error().To(HaveOccurred(), "an overlay that does not exist should be an error")
	})
})
