package overlay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func testRoot(t testing.TB) string {
	t.Helper()
	root := t.TempDir()
	gittest.NewRepo(t, root, "alpha")
	gittest.NewRepo(t, root, "beta")
	return root
}

func runJob(t testing.TB, fn jobs.Func) {
	t.Helper()
	var lines []string
	Expect(fn(context.Background(), func(s string) { lines = append(lines, s) })).To(Succeed())
}

func noGates(context.Context, config.Stack, string, []string, func(string)) error { return nil }

// resolvedConfig mimics `docker compose config --format json`: paths are absolute.
func resolvedConfig(t testing.TB, root string) []byte {
	t.Helper()
	cfg := map[string]any{"services": map[string]any{
		"web": map[string]any{
			"build": map[string]any{"context": filepath.Join(root, "alpha", "app")},
			"volumes": []any{
				map[string]any{"type": "bind", "source": filepath.Join(root, "alpha", "conf"), "target": "/etc/conf", "read_only": true},
				map[string]any{"type": "bind", "source": filepath.Join(root, "beta", "shared"), "target": "/opt/shared"},
				map[string]any{"type": "bind", "source": filepath.Join(root, "alpha-old", "x"), "target": "/opt/old"},
				map[string]any{"type": "volume", "source": "data", "target": "/data"},
			},
		},
		"db":    map[string]any{"image": "mysql:8.0", "volumes": []any{map[string]any{"type": "bind", "source": filepath.Join(root, "alpha", "db"), "target": "/var/lib/mysql"}}},
		"cache": map[string]any{"image": "redis:7"},
	}}
	return mustJSON(t, cfg)
}

var _ = ginkgo.Describe("Overlays", func() {
	ginkgo.It("override only mapped services and repository paths", func() {
		t := ginkgo.GinkgoTB()
		root := "/work"
		stack := config.Stack{ServiceRepos: map[string][]string{
			"web": {"alpha"},
			"db":  {"alpha"},
		}}
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/x"}}}

		data, err := Override(resolvedConfig(t, root), stack, root, o)
		Expect(err).NotTo(HaveOccurred())
		var got struct {
			Services map[string]struct {
				Build   map[string]string `json:"build"`
				Volumes []map[string]any  `json:"volumes"`
			} `json:"services"`
		}
		Expect(json.Unmarshal(data, &got)).To(Succeed())

		wt := filepath.Join(root, ".worktrees", "login", "alpha")
		web := got.Services["web"]
		Expect(web.Build["context"]).To(Equal(filepath.Join(wt, "app")))
		Expect(web.Volumes).To(HaveLen(1))
		Expect(web.Volumes[0]["source"]).To(Equal(filepath.Join(wt, "conf")))
		Expect(web.Volumes[0]["target"]).To(Equal("/etc/conf"))
		Expect(web.Volumes[0]["read_only"]).To(BeTrue())
		if db := got.Services["db"]; len(db.Volumes) != 1 || db.Volumes[0]["source"] != filepath.Join(wt, "db") {
			ginkgo.Fail(fmt.Sprintf("db mount not redirected: %+v", db.Volumes))
		}
		if _, ok := got.Services["cache"]; ok {
			ginkgo.Fail("unmapped service must not appear in the override")
		}
	})

	ginkgo.It("leave services from unrelated repositories alone", func() {
		t := ginkgo.GinkgoTB()
		root := "/work"
		stack := config.Stack{ServiceRepos: map[string][]string{"web": {"beta"}}}
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/x"}}}

		data, err := Override(resolvedConfig(t, root), stack, root, o)
		Expect(err).NotTo(HaveOccurred())
		if got, err := serviceDefs(data); err != nil || len(got) != 0 {
			ginkgo.Fail(fmt.Sprintf("expected no overridden services, got %v, error %v", got, err))
		}
	})

	ginkgo.It("provision worktrees, report status and tear down", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		ctx := context.Background()
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{
			{Repo: "alpha", Branch: "feature/a"},
			{Repo: "beta", Branch: "feature/b"},
		}}
		runJob(t, Provision(root, o.ID, o.Repos))

		for _, st := range Status(ctx, root, o) {
			Expect(st.Exists).To(BeTrue())
		}
		runJob(t, Provision(root, o.ID, o.Repos))

		runJob(t, Teardown(root, o.ID, []string{"alpha", "beta"}, workspace.RemoveClean, nil))
		for _, st := range Status(ctx, root, o) {
			Expect(st.Exists).To(BeFalse())
		}
	})

	ginkgo.It("preview files from the overlay worktree", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		runJob(t, Provision(root, o.ID, o.Repos))
		path := WorktreePath(root, o.ID, "alpha")
		Expect(os.Mkdir(filepath.Join(path, "scratch"), 0o755)).To(Succeed())
		for _, file := range []string{filepath.Join(path, "README"), filepath.Join(path, "scratch", "first"), filepath.Join(path, "scratch", "second"), filepath.Join(root, "alpha", "canonical-only")} {
			Expect(os.WriteFile(file, []byte("changes\n"), 0o644)).To(Succeed())
		}
		st := Status(context.Background(), root, o)[0]
		Expect(st.Changed).To(BeNumerically("==", 3))
		Expect(st.Preview).NotTo(BeNil())
		Expect(slices.Equal(st.Preview.Modified, []string{"README"})).To(BeTrue())
		Expect(slices.Equal(st.Preview.Untracked, []string{"scratch/first", "scratch/second"})).To(BeTrue())
	})

	ginkgo.It("require a base stack for activation", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a"}}}
		if err := Activate(root, config.Stack{}, o, nil, noGates)(context.Background(), func(string) {}); err == nil || !strings.Contains(err.Error(), "no compose files") {
			ginkgo.Fail("activating without a base stack must fail with an error, not panic")
		}
	})

	ginkgo.It("require a usable name for the ID", func() {
		Expect(ID("Login Fix!")).To(Equal("login-fix"))
		Expect(ID("!!!")).Error().To(HaveOccurred(), "expected an error for a name with no usable characters")
	})

	ginkgo.It("accept a file or command as a step", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a", Pre: config.Steps{{Name: "touch", Run: "touch from-command.txt"}}}}}
		runJob(t, Provision(root, o.ID, o.Repos))
		wt := WorktreePath(root, o.ID, "alpha")

		Expect(runScripts(context.Background(), root, o, pre, func(string) {})).To(Succeed())
		if _, err := os.Stat(filepath.Join(wt, "from-command.txt")); err != nil {
			ginkgo.Fail(fmt.Sprintf("command step did not run in the worktree: %v", err))
		}

		Expect(os.WriteFile(filepath.Join(wt, "post.sh"), []byte("touch from-file.txt\n"), 0o644)).To(Succeed())
		o.Repos[0].Post = config.Steps{{Name: "file", Run: "post.sh"}}
		Expect(runScripts(context.Background(), root, o, post, func(string) {})).To(Succeed())
		if _, err := os.Stat(filepath.Join(wt, "from-file.txt")); err != nil {
			ginkgo.Fail(fmt.Sprintf("script file did not run in the worktree: %v", err))
		}

		o.Repos[0].Post = config.Steps{{Name: "fails", Run: "exit 3"}}
		Expect(runScripts(context.Background(), root, o, post, func(string) {})).To(HaveOccurred(), "a failing command must fail the step")

		o.Repos[0].Post = config.Steps{{Name: "several", Run: "touch first.txt\nfalse\ntouch after-failure.txt\n"}}
		var logged []string
		Expect(runScripts(context.Background(), root, o, post, func(line string) { logged = append(logged, line) })).To(HaveOccurred(), "a failing line must fail a multi-line step")
		if _, err := os.Stat(filepath.Join(wt, "first.txt")); err != nil {
			ginkgo.Fail(fmt.Sprintf("the first line did not run: %v", err))
		}
		Expect(os.Stat(filepath.Join(wt, "after-failure.txt"))).Error().To(HaveOccurred(), "the step kept running after a command failed")
		Expect(logged).NotTo(BeEmpty())
		Expect(logged[0]).To(ContainSubstring("several: touch first.txt … (+2 lines)"))
	})

	ginkgo.It("pass the environment to steps and the stack", func() {
		t := ginkgo.GinkgoTB()
		root := testRoot(t)
		o := config.Overlay{ID: "login", Repos: []config.OverlayRepo{{Repo: "alpha", Branch: "feature/a", Pre: config.Steps{{Run: "echo $FEATURE_FLAG > flag.txt"}}}},
			Env: map[string]string{"FEATURE_FLAG": "on"}}
		runJob(t, Provision(root, o.ID, o.Repos))
		Expect(runScripts(context.Background(), root, o, pre, func(string) {})).To(Succeed())
		got, err := os.ReadFile(filepath.Join(WorktreePath(root, o.ID, "alpha"), "flag.txt"))
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.TrimSpace(string(got))).To(Equal("on"))

		base := config.Stack{ComposeFiles: []string{filepath.Join(root, "alpha", "compose.yml")}}
		running, err := Running(context.Background(), root, base, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(running.Env).To(ContainElement("FEATURE_FLAG=on"))
		compared, err := PrepareOverlay(context.Background(), root, base, o)
		Expect(err).NotTo(HaveOccurred())
		Expect(compared.Env).To(BeEmpty())
	})

	ginkgo.It("report every failed replica during activation", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		docker := `#!/bin/sh
if [ "$1" = logs ]; then
  echo "startup failure"
else
  echo '[{"Name":"web-1","Service":"web","State":"exited","Status":"Exited (1)"},{"Name":"web-2","Service":"web","State":"running"},{"Name":"init","Service":"init","State":"exited","Status":"Exited (0)"}]'
fi
`
		Expect(os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o700)).To(Succeed())
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		var lines []string
		err := checkRunning(context.Background(), compose.Project{Files: []string{filepath.Join(dir, "compose.yml")}}, []string{"web", "init", "missing"}, func(s string) { lines = append(lines, s) })
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("web-1"))
		Expect(err.Error()).To(ContainSubstring("missing has no container"))
		Expect(err.Error()).NotTo(ContainSubstring("init"))
		Expect(strings.Join(lines, "\n")).To(ContainSubstring("startup failure"))
	})

	ginkgo.It("allow annotation changes while rejecting changed switch inputs", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		stack := config.Stack{ID: "dev"}
		from := config.Overlay{ID: "from"}
		to := config.Overlay{ID: "to"}
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.PutStack(stack)
			s.ActiveStackID = stack.ID
			s.SetRunningOverlay(&from, 1)
			for _, o := range []config.Overlay{from, to} {
				o.Annotations = map[string]json.RawMessage{"agents.createdBy": json.RawMessage(`"agent"`)}
				s.PutOverlay(o)
			}
			return nil
		})).To(Succeed())
		changed := to
		changed.Env = map[string]string{"SERVICE": "other"}
		Expect(publishActivation(root, stack, &from, &changed)).To(HaveOccurred(), "published an activation with outdated environment variables")
		Expect(publishActivation(root, stack, &from, &to)).To(Succeed())
		s, err := config.LoadSettings(root)
		Expect(err).NotTo(HaveOccurred())
		Expect(s.ActiveOverlayID).To(Equal(to.ID))
		for _, id := range []string{from.ID, to.ID} {
			o, err := s.FindOverlay(id)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(o.Annotations["agents.createdBy"])).To(Equal(`"agent"`))
		}
	})

	ginkgo.It("preserve the published override on failed reactivation", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		docker := `#!/bin/sh
case "$1" in
ps) exit 0;;
compose)
  case "$*" in
    *" config "*) printf '{"services":{}}';;
    *" ps "*) test ! -f fail-health || exit 1; printf '[]';;
    *) exit 9;;
  esac;;
*) exit 9;;
esac
`
		Expect(os.WriteFile(filepath.Join(root, "docker"), []byte(docker), 0o700)).To(Succeed())
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		stack := config.Stack{ID: "dev", ProjectName: "demo", ComposeFiles: []string{filepath.Join(root, "compose.yml")}}
		o := config.Overlay{ID: "feature"}
		Expect(config.UpdateSettings(root, func(s *config.Settings) error {
			s.PutStack(stack)
			s.PutOverlay(o)
			s.ActiveStackID = stack.ID
			return nil
		})).To(Succeed())
		active := func() *config.Overlay {
			t.Helper()
			s, err := config.LoadSettings(root)
			Expect(err).NotTo(HaveOccurred())
			current, err := s.ActiveOverlay(stack.ID)
			Expect(err).NotTo(HaveOccurred())
			return current
		}
		runningOverride := func() string {
			t.Helper()
			current := active()
			Expect(current).NotTo(BeNil(), "expected an active overlay")
			p, err := Running(ctx, root, stack, *current)
			Expect(err).NotTo(HaveOccurred())
			Expect(p.Files).To(HaveLen(2))
			Expect(os.ReadFile(p.Files[1])).Error().NotTo(HaveOccurred())
			return p.Files[1]
		}
		var points []string
		record := func(_ context.Context, _ config.Stack, point string, _ []string, _ func(string)) error {
			points = append(points, point)
			return nil
		}
		runJob(t, Activate(root, stack, o, nil, record))
		Expect(slices.Equal(points, []string{gates.OverlayBeforeActivate, gates.OverlayAfterActivate})).To(BeTrue())
		first := runningOverride()
		// A gate refusing before activation leaves the published override.
		refuse := func(_ context.Context, _ config.Stack, point string, _ []string, _ func(string)) error {
			return errors.New(point + " refused")
		}
		if err := Activate(root, stack, o, active(), refuse)(ctx, func(string) {}); err == nil || err.Error() != "overlay.beforeActivate refused" {
			ginkgo.Fail(fmt.Sprintf("reactivation with a refusing gate: %v", err))
		}
		Expect(runningOverride()).To(Equal(first))
		marker := filepath.Join(root, "fail-health")
		Expect(os.WriteFile(marker, nil, 0o600)).To(Succeed())
		Expect(Activate(root, stack, o, active(), noGates)(ctx, func(string) {})).To(HaveOccurred(), "reactivation succeeded with failing health check")
		Expect(runningOverride()).To(Equal(first))
		Expect(os.Remove(marker)).To(Succeed())
		runJob(t, Activate(root, stack, o, active(), noGates))
		Expect(runningOverride()).NotTo(Equal(first), "expected a fresh override after successful activation")
		// A gate refusing before deactivation leaves the overlay running.
		if err := Deactivate(root, stack, *active(), refuse)(ctx, func(string) {}); err == nil || err.Error() != "overlay.beforeActivate refused" {
			ginkgo.Fail(fmt.Sprintf("deactivation with a refusing gate: %v", err))
		}
		Expect(active()).NotTo(BeNil(), "a refused deactivation stopped the overlay")
		points = nil
		runJob(t, Deactivate(root, stack, *active(), record))
		Expect(slices.Equal(points, []string{gates.OverlayBeforeActivate})).To(BeTrue())
		Expect(active()).To(BeNil())
	})
})
