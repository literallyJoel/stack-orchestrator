package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Settings export", func() {
	ginkgo.Context("shareable settings", func() {
		for _, test := range []struct {
			name       string
			automation bool
		}{{"metadata only", false}, {"include automation", true}} {
			ginkgo.It(test.name, func() {
				t := ginkgo.GinkgoTB()
				dir := t.TempDir()
				root := filepath.Join(dir, "workspace")
				appDir := filepath.Join(dir, "private-app-data")
				Expect(WriteWorkspace(appDir, root)).To(Succeed())
				Expect(os.WriteFile(filepath.Join(appDir, "mcp.json"), []byte(`{"token":"local-agent-token"}`), 0o600)).To(Succeed())

				settings := Settings{
					ActiveStackID:   "team-stack",
					ActiveOverlayID: "feature",
					Stacks: []Stack{{
						ID: "team-stack", Name: "Team stack", ProjectName: "dev",
						ComposeFiles: []string{
							filepath.Join(root, "repo", "compose.yml"),
							filepath.Join(dir, "workspace-private", "machine-only.yml"),
							filepath.Join(root, "repo", "compose.override.yml"),
						},
						Profiles:     []string{"dev"},
						ServiceRepos: map[string][]string{"api": {"repo"}},
						ServiceTags:  map[string][]string{"api": {"Team/API"}},
						ComposeHook:  "./scripts/compose-hook",
						Checks: []Check{
							{ID: "docker", Name: "Docker", Run: "docker info", Warning: true, Hint: "Start Docker", Fixes: []CheckFix{
								{ID: "start", Label: "Start Docker", Run: "./scripts/start-docker"},
								{ID: "retry", Label: "Retry", Run: "./scripts/wait-for-docker"},
							}},
						},
					}},
					Overlays: []Overlay{{
						ID:  "feature",
						Env: map[string]string{"PRIVATE_ENV_NAME": "private-env-value"},
						Repos: []OverlayRepo{{
							Repo: "repo", Branch: "feature/new-ui",
							Pre: Steps{{Name: "Before", Run: "./scripts/before"}}, Post: Steps{{Run: "./scripts/after"}},
						}},
					}},
					RepoTags:    map[string][]string{"repo": {"Team"}},
					OverlayTags: map[string][]string{"feature": {"Team"}},
					CheckTags:   map[string]map[string][]string{"team-stack": {"docker": {"Tooling"}}},
				}
				Expect(UpdateSettings(root, func(set *Settings) error { *set = settings; return nil })).To(Succeed())

				data, err := Export(root, test.automation)
				Expect(err).NotTo(HaveOccurred())
				for _, private := range []string{
					root, "workspaceRoot", "machine-only.yml", "private-app-data", "local-agent-token",
					"PRIVATE_ENV_NAME", "private-env-value", `"env"`, "activeStackId", "activeOverlayId",
				} {
					Expect(string(data)).NotTo(ContainSubstring(private))
				}
				var out workspaceExport
				Expect(json.Unmarshal(data, &out)).To(Succeed())
				Expect(out.Version).To(BeNumerically("==", 1))
				Expect(out.Stacks).To(HaveLen(1))
				Expect(out.Overlays).To(HaveLen(1))
				stack := out.Stacks[0]
				Expect(slices.Equal(stack.ComposeFiles, []string{"repo/compose.yml", "repo/compose.override.yml"})).To(BeTrue())
				Expect(stack.OmittedComposeFiles).To(BeNumerically("==", 1))
				Expect(slices.Equal(stack.Profiles, []string{"dev"})).To(BeTrue())
				Expect(slices.Equal(stack.ServiceRepos["api"], []string{"repo"})).To(BeTrue())
				Expect(slices.Equal(stack.ServiceTags["api"], []string{"Team/API"})).To(BeTrue())
				repo := out.Overlays[0].Repos[0]
				Expect(repo.Repo).To(Equal("repo"))
				Expect(repo.Branch).To(Equal("feature/new-ui"))
				Expect(slices.Equal(out.RepoTags["repo"], []string{"Team"})).To(BeTrue())
				Expect(slices.Equal(out.OverlayTags["feature"], []string{"Team"})).To(BeTrue())
				Expect(slices.Equal(out.CheckTags["team-stack"]["docker"], []string{"Tooling"})).To(BeTrue())
				check := stack.Checks[0]
				Expect(check.ID).To(Equal("docker"))
				Expect(check.Name).To(Equal("Docker"))
				Expect(check.Warning).To(BeTrue())
				if test.automation {
					Expect(stack.ComposeHook).To(Equal(settings.Stacks[0].ComposeHook))
					Expect(check.Run).To(Equal("docker info"))
					Expect(check.Hint).To(Equal("Start Docker"))
					Expect(check.Fixes).To(HaveLen(2))
					Expect(check.Fixes[1].Run).To(Equal("./scripts/wait-for-docker"))
					Expect(repo.Pre).To(HaveLen(1))
					Expect(repo.Pre[0].Name).To(Equal("Before"))
					Expect(repo.Pre[0].Run).To(Equal("./scripts/before"))
					Expect(repo.Post).To(HaveLen(1))
					Expect(repo.Post[0].Run).To(Equal("./scripts/after"))
				} else {
					for _, field := range []string{`"composeHook"`, `"run"`, `"hint"`, `"fixes"`, `"pre"`, `"post"`} {
						Expect(string(data)).NotTo(ContainSubstring(field))
					}
				}
			})
		}
	})

	ginkgo.It("protects saved settings from being overwritten", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		root, appDir := filepath.Join(dir, "workspace"), filepath.Join(dir, "app")
		Expect(UpdateSettings(root, func(set *Settings) error { set.ActiveStackID = "keep"; return nil })).To(Succeed())
		Expect(WriteWorkspace(appDir, root)).To(Succeed())
		alias := filepath.Join(dir, "alias")
		Expect(os.Symlink(StateDir(root), alias)).To(Succeed())
		for _, path := range []string{SettingsPath(root), filepath.Join(alias, settingsName), filepath.Join(appDir, workspaceName)} {
			Expect(ExportDestination(root, appDir, path)).Error().To(HaveOccurred(), "allowed export over %s", path)
		}
		share := filepath.Join(dir, "share.json")
		path, err := ExportDestination(root, appDir, share)
		realDir, realErr := filepath.EvalSymlinks(dir)
		Expect(realErr).NotTo(HaveOccurred())
		Expect(err).NotTo(HaveOccurred())
		Expect(path).To(Equal(filepath.Join(realDir, "share.json")))
	})

	ginkgo.It("works without a local workspace", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		t.Chdir(dir)
		appDir := filepath.Join(dir, "app")
		for _, folder := range []string{appDir, filepath.Join(dir, stateDirName)} {
			Expect(os.Mkdir(folder, 0700)).To(Succeed())
		}
		Expect(ExportDestination("", appDir, filepath.Join(appDir, "settings"))).Error().To(HaveOccurred(), "allowed overwriting desktop settings")
		if _, err := ExportDestination("", appDir, filepath.Join(dir, stateDirName, "share.json")); err != nil {
			ginkgo.Fail(fmt.Sprintf("an unselected workspace should be available: %v", err))
		}
	})
})
