package server

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Migration plugin", func() {
	// The migration prints the page the new
	// image serves and passes only if it says "ok", so the commit being rolled
	// out decides the outcome, and the output shows the image it ran with.
	ginkgo.It("blocks rollout on failure and continues on success", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if exec.Command("docker", "info").Run() != nil {
			ginkgo.Skip("docker is not available")
		}
		project := fmt.Sprintf("so-migrate-%d", time.Now().UnixNano())
		root := t.TempDir()
		commits := deployRepo(t, root, project, "v1\n", "v2 bad\n", "v3 ok\n")
		broken, passing := commits[1], commits[2]

		composeFile := filepath.Join(root, "app", "compose.yml")
		cleanUp(t, compose.Project{Name: project, Files: []string{composeFile}})
		srv, plugins := deployServer(t, root, config.Stack{ComposeFiles: []string{composeFile}, ProjectName: project})
		installBuiltPluginOn(t, plugins, "deploy-migrations")
		page := "/usr/share/nginx/html/index.html"
		Expect(plugins.SetSettings("deploy-migrations", map[string]any{"stacks": map[string]any{
			"prod": map[string]any{"service": "web", "command": []any{"sh", "-c", "cat " + page + "; grep -q ok " + page}},
		}})).To(Succeed())

		stacks := &StackService{d: srv.Deps}
		// A failed first start may have left a created container. There is no
		// live service to swap yet, so its migration must not run here.
		if out, err := exec.Command("docker", "compose", "-p", project, "-f", composeFile, "create", "web").CombinedOutput(); err != nil {
			ginkgo.Fail(fmt.Sprintf("create: %v\n%s", err, out))
		}
		Expect(stacks.SetStrategy("prod", "web", "deploy")).To(Succeed())
		job, err := stacks.Up("prod")
		Expect(err).NotTo(HaveOccurred())
		if info, _ := srv.Deps.Jobs.Wait(ctx, job.ID); info.Status != "succeeded" {
			out, _ := srv.Deps.Jobs.Output(job.ID)
			ginkgo.Fail(fmt.Sprintf("up %s: %s\n%s", info.Status, info.Error, strings.Join(out, "\n")))
		}
		port, err := exec.Command("docker", "compose", "-p", project, "-f", composeFile, "port", "traefik", "80").Output()
		Expect(err).NotTo(HaveOccurred())
		poll := newPoller(t, "http://"+strings.TrimSpace(string(port))+"/")
		poll.waitFor("v1")
		poll.start()

		serving := func() string {
			t.Helper()
			out, err := exec.Command("docker", "compose", "-p", project, "-f", composeFile, "ps", "--all", "--quiet", "web").Output()
			Expect(err).NotTo(HaveOccurred())
			return strings.Join(strings.Fields(string(out)), " ")
		}
		// jobOutput is the output of the rollout's job at ref, which has the
		// migration's.
		jobOutput := func(ref string) string {
			t.Helper()
			for _, job := range srv.Deps.Jobs.List() {
				if strings.HasSuffix(job.Title, ref) {
					out, _ := srv.Deps.Jobs.Output(job.ID)
					return strings.Join(out, "\n")
				}
			}
			ginkgo.Fail(fmt.Sprintf("no job for a rollout to %s", ref))
			return ""
		}

		before := serving()
		Expect(callPlugin(t, srv, "deploy.Rollout", "prod", broken)).Error().To(HaveOccurred(), "the rollout of a failing migration succeeded")
		Expect(jobOutput(broken)).To(ContainSubstring("v2 bad"))
		// The old containers are the only ones left, and they still serve.
		Expect(serving()).To(Equal(before))
		poll.reads(t, "v1")

		if _, err := callPlugin(t, srv, "deploy.Rollout", "prod", passing); err != nil {
			ginkgo.Fail(fmt.Sprintf("the rollout of a passing migration: %v\n%s", err, jobOutput(passing)))
		}
		Expect(jobOutput(passing)).To(ContainSubstring("v3 ok"))
		poll.reads(t, "v3 ok")
		poll.stop()
		Expect(len(poll.failures)).To(BeNumerically("<=", 0))
	})

	ginkgo.It("keeps commands scoped to their workspace", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		fakeDocker(t)
		first, second := t.TempDir(), t.TempDir()
		stack := config.Stack{ID: "prod", ComposeFiles: []string{filepath.Join(first, "compose.yml")}, ProjectName: "prod"}
		srv, plugins := deployServer(t, first, stack)
		installBuiltPluginOn(t, plugins, "deploy-migrations")
		Expect(config.UpdateSettings(second, func(set *config.Settings) error {
			set.PutStack(stack)
			return nil
		})).To(Succeed())
		if _, err := srv.plugins.Call(ctx, "deploy-migrations.Set", []json.RawMessage{
			[]byte(`"prod"`), []byte(`"web"`), []byte(`["migrate"]`),
		}); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		get := func(root string) bool {
			t.Helper()
			Expect(config.WriteWorkspace(srv.Deps.AppDir, root)).To(Succeed())
			raw, err := callPlugin(t, srv, "deploy-migrations.Get", "prod")
			Expect(err).NotTo(HaveOccurred())
			var state struct{ Migration *struct{ Service string } }
			Expect(json.Unmarshal(raw, &state)).To(Succeed())
			return state.Migration != nil
		}
		Expect(get(second)).To(BeFalse(), "second workspace inherited the first migration")
		Expect(get(first)).To(BeTrue(), "migration missing after switching back")
	})
})
