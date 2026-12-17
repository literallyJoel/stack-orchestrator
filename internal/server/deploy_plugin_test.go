package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	pluginstore "github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// deployComposeFile is a stack of Traefik in front of web, an nginx serving
// index.html built into its image. Traefik sees only the project's own
// containers. Asked to stop, web drains: it fails its health check, so
// Traefik stops sending it requests, and quits a few seconds later.
const deployComposeFile = `services:
  traefik:
    image: traefik:v3.7.17
    command:
      - --providers.docker.exposedbydefault=false
      - --providers.docker.constraints=Label(` + "`com.docker.compose.project`,`%[1]s`" + `)
      - --entrypoints.web.address=:80
    ports: ["127.0.0.1::80"]
    volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]
  web:
    build: .
    command: ["sh", "-c", "nginx -g 'daemon off;' & pid=$$!; trap 'touch /tmp/stopping; sleep 5; kill -QUIT $$pid' TERM; wait $$pid; wait $$pid"]
    stop_signal: SIGTERM
    healthcheck:
      test: ["CMD-SHELL", "test ! -f /tmp/stopping && wget -q -O /dev/null http://127.0.0.1/"]
      interval: 1s
      retries: 1
    labels:
      traefik.enable: "true"
      traefik.http.routers.web.entrypoints: web
      traefik.http.routers.web.rule: PathPrefix(` + "`/`" + `)
      traefik.http.services.web.loadbalancer.server.port: "80"
`

// deployRepo makes the repo "app" in root for the stack deployComposeFile
// describes, a clone of an origin where each of pages is a commit's
// index.html. The clone is at the first commit. It returns the commits' hashes.
func deployRepo(t testing.TB, root, project string, pages ...string) []string {
	t.Helper()
	src := gittest.NewRepo(t, t.TempDir(), "src")
	gittest.Write(t, src, "compose.yml", fmt.Sprintf(deployComposeFile, project))
	gittest.Write(t, src, "Dockerfile", "FROM nginx:alpine\nCOPY index.html /usr/share/nginx/html/\n")
	origin := filepath.Join(t.TempDir(), "origin.git")
	var commits []string
	for i, page := range pages {
		gittest.Write(t, src, "index.html", page)
		gittest.Run(t, src, "add", ".")
		gittest.Run(t, src, "commit", "-q", "-m", fmt.Sprintf("v%d", i+1))
		commits = append(commits, gittest.Run(t, src, "rev-parse", "HEAD"))
		if i == 0 {
			gittest.Run(t, src, "clone", "-q", "--bare", src, origin)
			gittest.Run(t, root, "clone", "-q", origin, "app")
		}
	}
	gittest.Run(t, src, "push", "-q", origin, "main")
	return commits
}

// deployServer is a server for the workspace root, with the deploy plugin
// running and stack as the stack "prod", whose service web comes from the
// repo app.
func deployServer(t testing.TB, root string, stack config.Stack) (*Server, *PluginService) {
	t.Helper()
	app := shortDir(t)
	Expect(config.WriteWorkspace(app, root)).To(Succeed())
	stack.ID, stack.Name, stack.ServiceRepos = "prod", "Prod", map[string][]string{"web": {"app"}}
	Expect(config.UpdateSettings(root, func(set *config.Settings) error {
		set.PutStack(stack)
		return nil
	})).To(Succeed())
	srv := New(app, nil)
	t.Cleanup(srv.Stop)
	plugins := &PluginService{d: srv.Deps, store: pluginstore.Open(app), host: srv.plugins, settings: srv.pluginSettings}
	return srv, installBuiltPluginOn(t, plugins, "deploy")
}

// callPlugin calls a plugin's method with string arguments.
func callPlugin(t testing.TB, srv *Server, method string, args ...string) (json.RawMessage, error) {
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		raw[i], _ = json.Marshal(a)
	}
	return srv.plugins.Call(t.Context(), method, raw)
}

// cleanUp removes the project's containers, network and images after the
// test, including the images the deploy plugin keeps.
func cleanUp(t testing.TB, project compose.Project) {
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = compose.Command(project, "down", "--volumes", "--remove-orphans", "--timeout", "1")(ctx, func(string) {})
		_ = exec.CommandContext(ctx, "docker", "image", "rm", project.Name+"-web:latest", project.Name+"-web:deploy-previous", project.Name+"-web:deploy-pending").Run() // #nosec G204 -- The test names its own images.
	})
}

// poller requests a page over and over, and records each request that fails.
type poller struct {
	url    string
	client http.Client
	done   chan struct{}
	ended  sync.WaitGroup

	mu       sync.Mutex
	failures []string
}

func newPoller(t testing.TB, url string) *poller {
	p := &poller{url: url, client: http.Client{Timeout: 10 * time.Second}, done: make(chan struct{})}
	t.Cleanup(p.stop)
	return p
}

func (p *poller) get() (string, error) {
	resp, err := p.client.Get(p.url)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	return strings.TrimSpace(string(body)), err
}

// start polls in the background until stop.
func (p *poller) start() {
	p.ended.Add(1)
	go func() {
		defer p.ended.Done()
		p.run()
	}()
}

func (p *poller) run() {
	for {
		select {
		case <-p.done:
			return
		case <-time.After(20 * time.Millisecond):
		}
		if _, err := p.get(); err != nil {
			p.mu.Lock()
			p.failures = append(p.failures, err.Error())
			p.mu.Unlock()
		}
	}
}

// Traefik discovers the service asynchronously.
func (p *poller) waitFor(body string) {
	ginkgo.GinkgoHelper()
	Eventually(p.get, time.Minute, 100*time.Millisecond).Should(Equal(body))
}

// reads checks the page reads body now.
func (p *poller) reads(t testing.TB, body string) {
	t.Helper()
	Expect(p.get()).To(Equal(body))
}

func (p *poller) stop() {
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	p.ended.Wait()
}

var _ = ginkgo.Describe("Deployment plugin", func() {
	// This spec is the deploy plugin's done condition: a rollout of a stack
	// behind Traefik serves every request while web's containers are swapped,
	// and a rollback brings back the image it ran before.
	ginkgo.It("rolls out without losing a request and rolls back", ginkgo.Label("docker"), func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if exec.Command("docker", "info").Run() != nil {
			ginkgo.Skip("docker is not available")
		}
		project := fmt.Sprintf("so-deploy-%d", time.Now().UnixNano())
		root := t.TempDir()

		// The stack's repo is a clone, and its next version is only on origin, so
		// the rollout has to fetch it.
		commits := deployRepo(t, root, project, "v1\n", "v2\n", "v3\n")
		v2, v3 := commits[1], commits[2]

		composeFile := filepath.Join(root, "app", "compose.yml")
		cleanUp(t, compose.Project{Name: project, Files: []string{composeFile}})
		srv, plugins := deployServer(t, root, config.Stack{ComposeFiles: []string{composeFile}, ProjectName: project})
		stacks := &StackService{d: srv.Deps}
		job, err := stacks.Up("prod")
		Expect(err).NotTo(HaveOccurred())
		if info, _ := srv.Deps.Jobs.Wait(ctx, job.ID); info.Status != "succeeded" {
			out, _ := srv.Deps.Jobs.Output(job.ID)
			ginkgo.Fail(fmt.Sprintf("up %s: %s\n%s", info.Status, info.Error, strings.Join(out, "\n")))
		}
		Expect(stacks.SetStrategy("prod", "web", "deploy")).To(Succeed())

		port, err := exec.Command("docker", "compose", "-p", project, "-f", composeFile, "port", "traefik", "80").Output()
		Expect(err).NotTo(HaveOccurred())
		poll := newPoller(t, "http://"+strings.TrimSpace(string(port))+"/")
		poll.waitFor("v1")
		poll.start()

		call := func(method string, args ...string) json.RawMessage {
			t.Helper()
			result, err := callPlugin(t, srv, method, args...)
			if err != nil {
				var out []string
				for _, job := range srv.Deps.Jobs.List() {
					if job.Status == "failed" {
						out, _ = srv.Deps.Jobs.Output(job.ID)
					}
				}
				ginkgo.Fail(fmt.Sprintf("%s: %v\n%s", method, err, strings.Join(out, "\n")))
			}
			return result
		}
		call("deploy.Rollout", "prod", v2)
		poll.reads(t, "v2")
		// The checkout stays at v2, so v1 can only come from the kept image.
		call("deploy.Rollback", "prod")
		poll.reads(t, "v1")
		// A second rollback goes back to the images the first replaced.
		call("deploy.Rollback", "prod")
		poll.reads(t, "v2")

		// The host's fake plugin refuses every swap before the switch, so v3
		// never takes traffic.
		manifest := `{"id": "fake", "name": "Fake", "version": "1.0.0", "contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"},
		"server": {"command": ["bin/fake", "ok"]}, "contributes": [{"point": "core.gate", "version": "^0.1.0"}],
		"gates": [{"point": "swap.beforeSwitch"}]}`
		exe := plugintest.Build(t, "../plugin/host/testdata/fakeplugin")
		Expect(plugins.InstallFile(writePluginArchive(t, manifest, map[string][]byte{"bin/fake": exe}))).To(Succeed())
		Expect(plugins.Enable("fake")).To(Succeed())
		waitForState(plugins, "fake", host.Running)
		Expect(callPlugin(t, srv, "deploy.Rollout", "prod", v3)).Error().To(HaveOccurred(), "rolled out past a gate that refuses")
		poll.reads(t, "v2")
		poll.stop()
		// A later start must run v2 again, not the build the gate refused.
		inspect := func(args ...string) string {
			t.Helper()
			out, err := exec.Command("docker", args...).Output() // #nosec G204 -- The test names its own project.
			Expect(err).NotTo(HaveOccurred())
			return strings.TrimSpace(string(out))
		}
		container := inspect("compose", "-p", project, "-f", composeFile, "ps", "-q", "web")
		if latest, runs := inspect("image", "inspect", "--format", "{{.Id}}", project+"-web:latest"), inspect("inspect", "--format", "{{.Image}}", container); latest != runs {
			ginkgo.Fail(fmt.Sprintf("%s-web:latest is %s, but web runs %s", project, latest, runs))
		}

		Expect(len(poll.failures)).To(BeNumerically("<=", 0))
		var status struct{ Current struct{ Kind, Ref string } }
		if err := json.Unmarshal(call("deploy.Status", "prod"), &status); err != nil || status.Current.Kind != "rollback" || status.Current.Ref != v2 {
			ginkgo.Fail(fmt.Sprintf("deploy.Status = %+v, %v; want the rollback to %s", status, err, v2))
		}
	})

	ginkgo.It("stops before the build when a deployment step fails", func() {
		t := ginkgo.GinkgoTB()
		root := t.TempDir()
		repo := gittest.NewRepo(t, root, "app")
		commit := gittest.Run(t, repo, "rev-parse", "HEAD")
		srv, plugins := deployServer(t, root, config.Stack{ComposeFiles: []string{filepath.Join(repo, "compose.yml")}, ProjectName: "prod"})

		// The host's fake plugin fails every deploy step.
		exe := plugintest.Build(t, "../plugin/host/testdata/fakeplugin")
		manifest := `{"id": "fake", "name": "Fake", "version": "1.0.0", "contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"},
		"server": {"command": ["bin/fake", "ok"]}, "dependencies": {"required": ["deploy"]},
		"contributes": [{"point": "deploy.step", "version": "^0.1.0"}]}`
		Expect(plugins.InstallFile(writePluginArchive(t, manifest, map[string][]byte{"bin/fake": exe}))).To(Succeed())
		Expect(plugins.Enable("fake")).To(Succeed())
		waitForState(plugins, "fake", host.Running)

		// The stack's compose file does not exist, so a build would fail otherwise.
		if _, err := callPlugin(t, srv, "deploy.Rollout", "prod", "main"); err == nil || err.Error() != "the fake plugin's step: not today" {
			ginkgo.Fail(fmt.Sprintf("Rollout = %v, want the step's refusal", err))
		}
		var history []struct {
			Status  string
			Commits map[string]string
		}
		result, err := callPlugin(t, srv, "deploy.History", "prod")
		if err := errors.Join(err, json.Unmarshal(result, &history)); err != nil || len(history) != 1 || history[0].Status != "failed" || history[0].Commits["app"] != commit {
			ginkgo.Fail(fmt.Sprintf("History = %+v, %v; want one failed rollout at %s", history, err, commit))
		}
	})
})
