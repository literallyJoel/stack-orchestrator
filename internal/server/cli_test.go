package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/gittest"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	pluginstore "github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// serveForCLI serves a server on appDir's socket and returns it, so a test can
// start jobs on it directly.
func serveForCLI(t testing.TB) (*Server, string) {
	t.Helper()
	appDir := shortDir(t)
	srv := New(appDir, nil)
	serveCLISocket(t, srv)
	return srv, appDir
}

func serveCLISocket(t testing.TB, srv *Server) {
	t.Helper()
	l, err := net.Listen("unix", SocketPath(srv.Deps.AppDir))
	Expect(err).NotTo(HaveOccurred())
	go func() { _ = srv.RPC.Serve(l) }()
	t.Cleanup(func() { _ = l.Close() })
}

func testCLI(appDir string, allow allowList, stdin string) (*cli, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	c := &cli{appDir: appDir, exe: "/opt/bin/stack-orchestrator-server", allow: allow,
		stdin: strings.NewReader(stdin), stdout: &stdout, stderr: &stderr, poll: 10 * time.Millisecond}
	return c, &stdout, &stderr
}

var _ = ginkgo.Describe("Command line", func() {
	ginkgo.It("prints call results as JSON", func() {
		t := ginkgo.GinkgoTB()
		_, appDir := serveForCLI(t)
		c, stdout, stderr := testCLI(appDir, nil, "")
		Expect(c.call([]string{"ServerService.Info"})).To(BeNumerically("==", 0), "stderr: %s", stderr)
		var info ServerInfo
		if err := json.Unmarshal(stdout.Bytes(), &info); err != nil || info.AppDir != appDir {
			ginkgo.Fail(fmt.Sprintf("output %q: %+v, %v", stdout, info, err))
		}
	})

	ginkgo.It("rejects unknown methods and invalid arguments", func() {
		t := ginkgo.GinkgoTB()
		c, _, stderr := testCLI(shortDir(t), nil, "")
		if code := c.call([]string{"StackService.Nope"}); code != 1 || !strings.Contains(stderr.String(), "no method StackService.Nope") {
			ginkgo.Fail(fmt.Sprintf("unknown method: exit %d, %q", code, stderr))
		}
		stderr.Reset()
		if code := c.call([]string{"StackService.Up"}); code != 1 || !strings.Contains(stderr.String(), "takes 1 argument (string), not 0") {
			ginkgo.Fail(fmt.Sprintf("missing argument: exit %d, %q", code, stderr))
		}
		stderr.Reset()
		if code := c.call([]string{"SettingsService.Get", "extra"}); code != 1 || !strings.Contains(stderr.String(), "takes no arguments") {
			ginkgo.Fail(fmt.Sprintf("extra argument: exit %d, %q", code, stderr))
		}
	})

	ginkgo.It("reports output write failures", func() {
		t := ginkgo.GinkgoTB()
		_, appDir := serveForCLI(t)
		for _, cmd := range []string{"methods", "call ServerService.Info"} {
			c, _, stderr := testCLI(appDir, allowList{"ServerService.Info"}, "")
			reader, writer := io.Pipe()
			reader.Close()
			c.stdout = writer
			if code := c.restricted(cmd); code != 1 || !strings.Contains(stderr.String(), io.ErrClosedPipe.Error()) {
				ginkgo.Fail(fmt.Sprintf("%s with a closed pipe: exit %d, %q", cmd, code, stderr))
			}
		}
	})

	ginkgo.Context("streams job output and returns its exit status", func() {
		for _, tt := range []struct {
			name string
			err  error
			code int
		}{
			{"succeeded", nil, 0},
			{"failed", errors.New("compose up failed"), 1},
		} {
			ginkgo.It(tt.name, func() {
				t := ginkgo.GinkgoTB()
				srv, appDir := serveForCLI(t)
				release := make(chan struct{})
				job := srv.Deps.Jobs.Start("deploy", func(ctx context.Context, log func(string)) error {
					log("pulling")
					<-release
					log("starting")
					return tt.err
				})
				c, stdout, stderr := testCLI(appDir, nil, "")
				client, err := c.connect(context.Background(), New("", nil).Contract())
				Expect(err).NotTo(HaveOccurred())
				defer client.Close()
				go func() {
					time.Sleep(50 * time.Millisecond)
					close(release)
				}()
				if code := c.follow(context.Background(), client, job); code != tt.code {
					ginkgo.Fail(fmt.Sprintf("exit %d, want %d: %s", code, tt.code, stderr))
				}
				Expect(stderr.String()).To(HavePrefix("pulling\nstarting\n"))
				var final jobs.Info
				if err := json.Unmarshal(stdout.Bytes(), &final); err != nil || final.ID != job.ID || final.Status == jobs.Running {
					ginkgo.Fail(fmt.Sprintf("final state %q: %+v, %v", stdout, final, err))
				}
			})
		}
	})

	ginkgo.It("handles interruption while polling a job", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv, appDir := serveForCLI(t)
		c, _, stderr := testCLI(appDir, nil, "")
		client, err := c.connect(specCtx, srv.Contract())
		Expect(err).NotTo(HaveOccurred())
		defer client.Close()
		ctx, cancel := context.WithCancel(specCtx)
		cancel()
		if code := c.follow(ctx, client, jobs.Info{ID: "job-1"}); code != 130 || !strings.Contains(stderr.String(), "job-1, which keeps running") {
			ginkgo.Fail(fmt.Sprintf("interrupted poll: exit %d, %q", code, stderr))
		}
	})

	ginkgo.It("follows only plugin jobs", func() {
		t := ginkgo.GinkgoTB()
		root, srv := gitPluginServer(t)
		serveCLISocket(t, srv)
		gittest.Run(t, workspace.RepoPath(root, "a"), "remote", "set-url", "origin", t.TempDir())
		c, stdout, stderr := testCLI(srv.Deps.AppDir, nil, "")
		if code := c.call([]string{"git.PullRequests"}); code != 0 || strings.TrimSpace(stdout.String()) != "[]" {
			ginkgo.Fail(fmt.Sprintf("expected an empty list with no GitHub repos: exit %d, stdout %q, stderr %q", code, stdout, stderr))
		}
		for _, test := range []struct {
			args []string
			want jobs.Status
			exit int
		}{
			{[]string{"git.SyncOverlay", "ov", "merge"}, jobs.Succeeded, 0},
			{[]string{"git.FetchAll"}, jobs.Failed, 1},
			{[]string{"--no-wait", "git.FetchAll"}, jobs.Running, 0},
		} {
			c, stdout, stderr := testCLI(srv.Deps.AppDir, nil, "")
			code := c.call(test.args)
			var job jobs.Info
			if err := json.Unmarshal(stdout.Bytes(), &job); err != nil || code != test.exit || job.Status != test.want {
				ginkgo.Fail(fmt.Sprintf("%v: exit %d, stdout %q, stderr %q", test.args, code, stdout, stderr))
			}
			if job.Status == jobs.Running {
				waitJob(t, srv.Deps, job, nil)
			}
		}
	})

	ginkgo.It("tracks new lines in a sliding output window", func() {
		for _, tt := range []struct {
			before, now, want []string
		}{
			{nil, []string{"a"}, []string{"a"}},
			{[]string{"a"}, []string{"a", "b"}, []string{"b"}},
			{[]string{"a", "b"}, []string{"a", "b"}, []string{}},
			// The job dropped "a" and "b" to make room.
			{[]string{"a", "b", "c"}, []string{"c", "d", "e"}, []string{"d", "e"}},
			{[]string{"a"}, []string{"x", "y"}, []string{"x", "y"}},
		} {
			if got := newLines(tt.before, tt.now); !slices.Equal(got, tt.want) {
				ginkgo.Fail(fmt.Sprintf("newLines(%q, %q) = %q, want %q", tt.before, tt.now, got, tt.want))
			}
		}
	})

	ginkgo.It("decodes arguments by parameter type", func() {
		sig := rpc.Signature{Params: []reflect.Type{
			reflect.TypeFor[string](),
			reflect.TypeFor[workspace.RemovalMode](),
			reflect.TypeFor[[]workspace.RepoStatus](),
		}}
		args, err := cliArgs("X.Y", sig, []string{"main", "discard", "-"}, strings.NewReader(`[{"name":"api"}]`+"\n"))
		Expect(err).NotTo(HaveOccurred())
		Expect(args[0]).To(Equal("main"))
		Expect(args[1]).To(Equal(workspace.RemovalMode("discard")))
		if repos := args[2].([]workspace.RepoStatus); len(repos) != 1 || repos[0].Name != "api" {
			ginkgo.Fail(fmt.Sprintf("JSON argument = %#v", args[2]))
		}
		input := strings.NewReader("a")
		if _, err := cliArgs("X.Y", sig, []string{"-", "-", "[]"}, input); err == nil || input.Len() != 1 {
			ginkgo.Fail("two stdin arguments must be rejected before reading")
		}
		Expect(cliArgs("X.Y", sig, []string{"main", "keep", "not json"}, nil)).Error().To(MatchError(ContainSubstring("argument 3")))
	})

	ginkgo.It("distinguishes null from false and zero", func() {
		for _, param := range []reflect.Type{reflect.TypeFor[bool](), reflect.TypeFor[int]()} {
			sig := rpc.Signature{Params: []reflect.Type{param}}
			if _, err := cliArgs("X.Y", sig, []string{"-"}, strings.NewReader(" null\n")); err == nil || !strings.Contains(err.Error(), "got null") {
				ginkgo.Fail(fmt.Sprintf("null for %s: %v", param, err))
			}
		}
	})

	ginkgo.It("runs only allow-listed methods in restricted mode", func() {
		t := ginkgo.GinkgoTB()
		_, appDir := serveForCLI(t)
		allow := allowList{"ServerService.Info", "JobService.*"}

		c, stdout, stderr := testCLI(appDir, allow, "")
		if code := c.restricted("stack-orchestrator-server call ServerService.Info"); code != 0 || !strings.Contains(stdout.String(), appDir) {
			ginkgo.Fail(fmt.Sprintf("allowed call: exit %d, %q %q", code, stdout, stderr))
		}

		c, _, stderr = testCLI(appDir, allow, "")
		if code := c.restricted("call ServerService.Stop true"); code != 1 || !strings.Contains(stderr.String(), "not allowed") {
			ginkgo.Fail(fmt.Sprintf("disallowed call: exit %d, %q", code, stderr))
		}

		c, stdout, _ = testCLI(appDir, allow, "")
		Expect(c.restricted("methods")).To(BeNumerically("==", 0))
		for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
			if !strings.HasPrefix(line, "ServerService.Info(") && !strings.HasPrefix(line, "JobService.") {
				ginkgo.Fail(fmt.Sprintf("methods listed %q", line))
			}
		}

		c, _, stderr = testCLI(appDir, allow, "")
		Expect(c.restricted("methods extra")).NotTo(BeNumerically("==", 0), "accepted an unexpected argument to methods")
		c, _, stderr = testCLI(appDir, allow, "")
		if code := c.restricted("sh -c id"); code != 1 || !strings.Contains(stderr.String(), "only `methods`, `call` and `plugins`") {
			ginkgo.Fail(fmt.Sprintf("other command: exit %d, %q", code, stderr))
		}
		c, _, stderr = testCLI(appDir, allowList{"JobService.["}, "")
		if code := c.restricted("methods"); code == 0 || !strings.Contains(stderr.String(), "invalid method pattern") {
			ginkgo.Fail(fmt.Sprintf("invalid pattern: exit %d, %q", code, stderr))
		}
	})

	ginkgo.It("splits quoted arguments like a shell", func() {
		for _, tt := range []struct {
			in   string
			want []string
		}{
			{"call StackService.Up main", []string{"call", "StackService.Up", "main"}},
			{`call X.Y '[{"name": "api"}]'`, []string{"call", "X.Y", `[{"name": "api"}]`}},
			{`call X.Y "a \"b\" \$c" d\ e`, []string{"call", "X.Y", `a "b" $c`, "d e"}},
			{"  call\t''  ", []string{"call", ""}},
			{"call \\\nX.Y a\\\nb \"c\\\nd\" 'e\\\nf'", []string{"call", "X.Y", "ab", "cd", "e\\\nf"}},
		} {
			got, err := splitWords(tt.in)
			Expect(err).NotTo(HaveOccurred())
			Expect(slices.Equal(got, tt.want)).To(BeTrue())
		}
		for _, bad := range []string{`call 'x`, `call "x`, `call X.Y abc\`} {
			Expect(splitWords(bad)).Error().To(HaveOccurred(), "splitWords(%q) accepted an incomplete command", bad)
		}
	})

	ginkgo.It("routes plugin commands to service methods", func() {
		t := ginkgo.GinkgoTB()
		_, appDir := serveForCLI(t)
		archive := writePluginArchive(t, uiPlugin("hello", "1.0.0", "^0.1.0"), nil)

		run := func(args ...string) (int, string, string) {
			c, stdout, stderr := testCLI(appDir, nil, "")
			code := c.plugins(args)
			return code, stdout.String(), stderr.String()
		}
		if code, _, stderr := run("install", archive); code != 0 {
			ginkgo.Fail(fmt.Sprintf("install: exit %d: %s", code, stderr))
		}
		if code, _, stderr := run("enable", "hello"); code != 0 {
			ginkgo.Fail(fmt.Sprintf("enable: exit %d: %s", code, stderr))
		}
		code, stdout, stderr := run("list")
		var list []PluginInfo
		if err := json.Unmarshal([]byte(stdout), &list); code != 0 || err != nil || len(list) != 1 || list[0].ID != "hello" || !list[0].Enabled {
			ginkgo.Fail(fmt.Sprintf("list: exit %d, %q, %v, %s", code, stdout, err, stderr))
		}
		if code, _, stderr := run("disable", "hello"); code != 0 {
			ginkgo.Fail(fmt.Sprintf("disable: exit %d: %s", code, stderr))
		}
		if code, stdout, _ := run("list"); code != 0 || strings.Contains(stdout, `"enabled": true`) {
			ginkgo.Fail(fmt.Sprintf("list after disable: exit %d, %q", code, stdout))
		}
		if code, _, stderr := run("logs", "hello"); code != 0 {
			ginkgo.Fail(fmt.Sprintf("logs: exit %d: %s", code, stderr))
		}
		if code, _, stderr := run("enable"); code != 1 || !strings.Contains(stderr, "Usage: plugins") {
			ginkgo.Fail(fmt.Sprintf("missing id: exit %d, %q", code, stderr))
		}
		if code, _, stderr := run("remove", "hello"); code != 1 || !strings.Contains(stderr, "Usage: plugins") {
			ginkgo.Fail(fmt.Sprintf("unknown command: exit %d, %q", code, stderr))
		}
	})

	ginkgo.It("applies the allow-list to restricted plugin commands", func() {
		t := ginkgo.GinkgoTB()
		_, appDir := serveForCLI(t)

		c, stdout, stderr := testCLI(appDir, allowList{"PluginService.List"}, "")
		if code := c.restricted("plugins list"); code != 0 || strings.TrimSpace(stdout.String()) != "[]" {
			ginkgo.Fail(fmt.Sprintf("allowed: exit %d, %q %q", code, stdout, stderr))
		}
		c, _, stderr = testCLI(appDir, allowList{"PluginService.List"}, "")
		if code := c.restricted("plugins enable hello"); code != 1 || !strings.Contains(stderr.String(), "PluginService.Enable is not allowed") {
			ginkgo.Fail(fmt.Sprintf("disallowed: exit %d, %q", code, stderr))
		}
	})

	ginkgo.It("reads plugin method arguments from the manifest", func() {
		t := ginkgo.GinkgoTB()
		appDir := shortDir(t)
		plugintest.Install(t, pluginstore.Open(appDir), `{"id": "demo", "name": "Demo", "version": "1.0.0",
		"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"}, "server": {"command": ["bin/demo"]},
		"methods": [{"name": "demo.Add", "params": [{"name": "name", "schema": {"type": "string"}}, {"name": "count", "schema": {"type": "integer"}}]}]}`)

		c, _, stderr := testCLI(appDir, nil, "")
		if code := c.call([]string{"demo.Add", "Ada"}); code != 1 || !strings.Contains(stderr.String(), "demo.Add takes 2 arguments") {
			ginkgo.Fail(fmt.Sprintf("wrong argument count: exit %d, %q", code, stderr))
		}
		stderr.Reset()
		if code := c.call([]string{"demo.Add", "Ada", "three"}); code != 1 || !strings.Contains(stderr.String(), "argument 2 of demo.Add") {
			ginkgo.Fail(fmt.Sprintf("a number given as text: exit %d, %q", code, stderr))
		}

		// methods lists it with the core's methods, and a key's allow list applies.
		c, stdout, _ := testCLI(appDir, allowList{"demo.*"}, "")
		if code := c.methods(); code != 0 || stdout.String() != "demo.Add(string, integer)\n" {
			ginkgo.Fail(fmt.Sprintf("methods: exit %d, %q", code, stdout))
		}
	})
})
