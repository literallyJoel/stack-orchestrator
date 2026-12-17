package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Stack service", func() {
	ginkgo.It("updates tags only for the selected service", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		app := t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		stack := config.Stack{
			ID:           "local",
			ComposeFiles: []string{"/missing-compose.yml"},
			Profiles:     []string{"dev"},
			ServiceTags:  map[string][]string{"worker": {"Platform/Workers"}},
		}
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(stack)
			return nil
		})).To(Succeed())
		service := &StackService{d: &Deps{AppDir: app}}

		tags := []string{"Local", "Platform/Cache"}
		got, err := service.SetServiceTags(stack.ID, "redis", tags)
		Expect(err).NotTo(HaveOccurred())
		stack.ServiceTags["redis"] = tags
		Expect(got).To(Equal(stack.ServiceTags))

		Expect(service.SetServiceTags(stack.ID, "redis", nil)).Error().NotTo(HaveOccurred())
		delete(stack.ServiceTags, "redis")
		settings, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		saved, err := settings.FindStack(stack.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(saved).To(Equal(stack))
	})

	ginkgo.It("updates and restarts from the active overlay checkout", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		root := filepath.Join(dir, "workspace")
		Expect(os.Mkdir(root, 0o755)).To(Succeed())
		write := func(path, value string, mode os.FileMode) {
			t.Helper()
			Expect(os.WriteFile(path, []byte(value), mode)).To(Succeed())
		}
		app := t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		origin := filepath.Join(dir, "origin.git")
		seed := filepath.Join(dir, "seed")
		canonical := filepath.Join(root, "repo")
		gittest.Run(t, dir, "init", "-q", "--bare", "-b", "main", origin)
		gittest.Run(t, dir, "clone", "-q", origin, seed)
		write(filepath.Join(seed, "base.txt"), "base", 0o644)
		gittest.Run(t, seed, "add", ".")
		gittest.Run(t, seed, "commit", "-qm", "base")
		gittest.Run(t, seed, "push", "-q", "origin", "main")
		gittest.Run(t, dir, "clone", "-q", origin, canonical)

		o := config.Overlay{ID: "preview", Repos: []config.OverlayRepo{{Repo: "repo", Branch: "feature"}}}
		worktree := overlay.WorktreePath(root, o.ID, "repo")
		gittest.Run(t, canonical, "worktree", "add", "-b", "feature", worktree)
		gittest.Run(t, worktree, "branch", "--set-upstream-to=origin/main", "feature")
		write(filepath.Join(seed, "update.txt"), "upstream update", 0o644)
		gittest.Run(t, seed, "add", ".")
		gittest.Run(t, seed, "commit", "-qm", "update")
		gittest.Run(t, seed, "push", "-q", "origin", "main")
		gittest.Run(t, canonical, "fetch", "-q", "origin")

		composeFile := filepath.Join(root, "compose.yml")
		write(composeFile, "services: {}\n", 0o644)
		stack := config.Stack{
			ID: "local", ComposeFiles: []string{composeFile}, ServiceRepos: map[string][]string{"web": {"repo"}},
		}
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(stack)
			set.ActiveStackID, set.ActiveOverlayID, set.Overlays = stack.ID, o.ID, []config.Overlay{o}
			return nil
		})).To(Succeed())
		restartLog := filepath.Join(dir, "restarted")
		write(filepath.Join(dir, "docker"), "#!/bin/sh\ntest -f \"$EXPECTED_UPDATE\" || exit 1\nprintf '%s' \"$*\" > \"$RESTART_LOG\"\n", 0o700)
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("EXPECTED_UPDATE", filepath.Join(worktree, "update.txt"))
		t.Setenv("RESTART_LOG", restartLog)
		manager := jobs.NewManager(nil)
		service := &StackService{d: &Deps{AppDir: app, Jobs: manager}}
		reviewed, err := service.ServiceRepoStatus(stack.ID, "web")
		Expect(err).NotTo(HaveOccurred())
		Expect(reviewed).To(HaveLen(1))
		Expect(reviewed[0].Path).To(Equal(worktree))
		Expect(reviewed[0].Behind).To(BeNumerically("==", 1))
		updates, err := service.ServiceUpdates(stack.ID)
		wantUpdates := []workspace.CheckoutPreview{{Repo: "repo", Behind: 1, Subjects: []string{"update"}}}
		Expect(err).NotTo(HaveOccurred())
		Expect(updates["web"]).To(Equal(wantUpdates))
		run := func(update func(string, string, []workspace.RepoStatus) (jobs.Info, error)) jobs.Info {
			t.Helper()
			info, err := update(stack.ID, "web", reviewed)
			Expect(err).NotTo(HaveOccurred())
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := manager.Wait(ctx, info.ID)
			Expect(err).NotTo(HaveOccurred())
			return result
		}
		dirty := filepath.Join(worktree, "dirty.txt")
		write(dirty, "keep my changes", 0o644)
		if job := run(service.UpdateAndRestart); job.Status != jobs.Failed || !strings.Contains(job.Error, "uncommitted") {
			ginkgo.Fail(fmt.Sprintf("dirty checkout should be refused: %+v", job))
		}
		if _, err := os.Stat(restartLog); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("dirty checkout should not restart: %v", err))
		}
		Expect(os.Remove(dirty)).To(Succeed())
		if job := run(service.UpdateServiceRepos); job.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("update failed: %+v", job))
		}
		if _, err := os.Stat(filepath.Join(worktree, "update.txt")); err != nil {
			ginkgo.Fail(fmt.Sprintf("overlay checkout was not updated: %v", err))
		}
		if _, err := os.Stat(restartLog); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("update unexpectedly invoked Docker: %v", err))
		}
		gittest.Run(t, worktree, "reset", "--hard", "HEAD^")
		if job := run(service.UpdateAndRestart); job.Status != jobs.Succeeded {
			ginkgo.Fail(fmt.Sprintf("update and restart failed: %+v", job))
		}
		if args, err := os.ReadFile(restartLog); err != nil || !strings.HasSuffix(string(args), "restart web") {
			ginkgo.Fail(fmt.Sprintf("restart command = %q, %v", args, err))
		}
		if _, err := os.Stat(filepath.Join(canonical, "update.txt")); !os.IsNotExist(err) {
			ginkgo.Fail(fmt.Sprintf("canonical checkout was updated: %v", err))
		}
		updates, err = service.ServiceUpdates(stack.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(updates).To(BeEmpty())
		write(filepath.Join(worktree, "feature.txt"), "local commit", 0o644)
		gittest.Run(t, worktree, "add", "feature.txt")
		gittest.Run(t, worktree, "commit", "-qm", "Add local feature")
		write(filepath.Join(worktree, "feature.txt"), "local changes", 0o644)
		write(filepath.Join(worktree, "untracked.txt"), "new file", 0o644)
		updates, err = service.ServiceUpdates(stack.ID)
		wantUpdates = []workspace.CheckoutPreview{{
			Repo: "repo", Ahead: 1, AheadSubjects: []string{"Add local feature"}, Subjects: []string{},
			Changed: 2, Modified: []string{"feature.txt"}, Untracked: []string{"untracked.txt"},
		}}
		Expect(err).NotTo(HaveOccurred())
		Expect(updates["web"]).To(Equal(wantUpdates))
	})

	ginkgo.It("rejects unrelated checkouts during inspection", func() {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		gittest.Run(t, root, "init", "-q", "repo")
		path := overlay.WorktreePath(root, "preview", "repo")
		gittest.Run(t, root, "init", "-q", path)
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.PutStack(config.Stack{ID: "local", ServiceRepos: map[string][]string{"web": {"repo"}}})
			s.PutOverlay(config.Overlay{ID: "preview", Repos: []config.OverlayRepo{{Repo: "repo", Branch: "main"}}})
			s.ActiveStackID, s.ActiveOverlayID = "local", "preview"
			return nil
		})).To(Succeed())
		service := StackService{d: &Deps{AppDir: app}}
		Expect(service.ServiceRepoStatus("local", "web")).Error().To(MatchError(ContainSubstring("linked worktree")))
		m := newAgentTools(service.d, nil)
		Expect(callTool[any](t, m, "overlay_changes", map[string]any{"id": "preview", "repo": "repo"})).Error().To(MatchError(ContainSubstring("linked worktree")))
	})

	ginkgo.It("reads shared checkouts once in service order", func() {
		t := ginkgo.GinkgoTB()
		root, app := t.TempDir(), t.TempDir()
		for _, repo := range []string{"a", "b"} {
			gittest.NewRepo(t, root, repo)
		}
		Expect(config.WriteWorkspace(app, root)).To(Succeed())
		stack := config.Stack{ID: "dev", ServiceRepos: map[string][]string{"web": {"b", "a", "b"}, "api": {"a"}}}
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(stack)
			return nil
		})).To(Succeed())
		// Record every Git request. Only status and the paths of the changes are needed.
		dir := t.TempDir()
		script := `#!/bin/sh
echo "$1" >> "$GIT_CALLS"
case "$1" in
  status) echo '? change' ;;
  --no-optional-locks) printf '?? change\0' ;;
  *) exit 1 ;;
esac
`
		Expect(os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GIT_CALLS", filepath.Join(dir, "calls"))
		service := &StackService{d: &Deps{AppDir: app}}
		updates, err := service.ServiceUpdates(stack.ID)
		web, api := updates["web"], updates["api"]
		Expect(err).NotTo(HaveOccurred())
		Expect(web).To(HaveLen(2))
		Expect(web[0].Repo).To(Equal("b"))
		Expect(web[1].Repo).To(Equal("a"))
		Expect(api).To(HaveLen(1))
		Expect(api[0].Repo).To(Equal("a"))
		calls, err := os.ReadFile(filepath.Join(dir, "calls"))
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Fields(string(calls))).To(HaveLen(4))
	})

	ginkgo.It("removes disabled profile containers on start or stop", ginkgo.Label("docker"), func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if exec.Command("docker", "info").Run() != nil {
			ginkgo.Skip("docker is not available")
		}
		file := filepath.Join(t.TempDir(), "compose.yml")
		const configYAML = `services:
  web:
    image: alpine:latest
    command: ["sleep", "600"]
    stop_grace_period: 1s
  worker:
    image: alpine:latest
    command: ["sleep", "600"]
    stop_grace_period: 1s
    profiles: [jobs]
`
		Expect(os.WriteFile(file, []byte(configYAML), 0o600)).To(Succeed())
		p := compose.Project{Name: fmt.Sprintf("so-profiles-%d", time.Now().UnixNano()), Files: []string{file}}
		ginkgo.DeferCleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			p.Profiles = []string{"jobs"}
			_ = compose.Down(p)(ctx, func(string) {})
		})
		app := t.TempDir()
		Expect(config.WriteWorkspace(app, filepath.Dir(file))).To(Succeed())
		Expect(config.UpdateSettings(filepath.Dir(file), func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "prod", ComposeFiles: p.Files, ProjectName: p.Name})
			return nil
		})).To(Succeed())
		d := &Deps{AppDir: app, Jobs: jobs.NewManager(nil)}
		stacks := &StackService{d: d}
		wait := func(job jobs.Info, err error) {
			t.Helper()
			Expect(err).NotTo(HaveOccurred())
			if done, err := d.Jobs.Wait(specCtx, job.ID); err != nil || done.Status != jobs.Succeeded {
				ginkgo.Fail(fmt.Sprintf("%s: %+v, %v", job.Title, done, err))
			}
		}
		profiles := func(names ...string) {
			t.Helper()
			Expect(stacks.SetProfiles("prod", names)).To(Succeed())
		}
		check := func(want ...string) {
			t.Helper()
			got, err := stacks.Status("prod")
			Expect(err).NotTo(HaveOccurred())
			names := make([]string, len(got))
			for i, c := range got {
				names[i] = c.Service
			}
			slices.Sort(names)
			Expect(slices.Equal(names, want)).To(BeTrue())
		}

		profiles("jobs")
		wait(stacks.Up("prod"))
		check("web", "worker")
		profiles()
		Expect((pluginStacks{d: d}).Up(specCtx, "prod", func(line string) { t.Log(line) })).To(Succeed())
		check("web")
		profiles("jobs")
		wait(stacks.Up("prod"))
		check("web", "worker")
		profiles()
		wait(stacks.Down("prod"))
		check()
	})
})
