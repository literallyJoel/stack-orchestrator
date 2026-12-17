package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// New RPC methods must be assigned to a role in roles.go or explicitly
// reserved for administrators here.
var adminOnly = []string{
	"ApprovalService.Decide",
	"FilesService.List",
	"PluginService.Disable", "PluginService.Enable", "PluginService.EnsureDependencies", "PluginService.Install", "PluginService.InstallFile", "PluginService.Offers", "PluginService.Pick", "PluginService.Remove", "PluginService.Restart", "PluginService.Rollback", "PluginService.SetSettings",
	"ServerService.ReleaseNotes", "ServerService.Stop", "ServerService.Update", "ServerService.Updates",
	"StatsService.PruneDocker",
	"SettingsService.DeleteStack", "SettingsService.EditTags", "SettingsService.ExportData", "SettingsService.SaveStack", "SettingsService.SetActiveStack", "SettingsService.SetTags", "SettingsService.SetWorkspaceRoot",
	"WorkspaceService.Checkpoint", "WorkspaceService.Clone", "WorkspaceService.FetchAll", "WorkspaceService.FetchRepo", "WorkspaceService.PruneWorktrees", "WorkspaceService.RemoveWorktree", "WorkspaceService.RemoveWorktreeWithMode", "WorkspaceService.Update",
}

// demoManifest has one plugin method marked readOnly and one not.
const demoManifest = `{"id": "demo", "name": "Demo", "version": "0.1.0",
	"contracts": {"protocol": "^0.1.0", "coreApi": "^0.1.0"}, "server": {"command": ["bin/demo"]},
	"methods": [{"name": "demo.Peek", "readOnly": true}, {"name": "demo.Poke"}]}`

// serverWithWebUsers is a server whose web plugin has a viewer, vic, an
// operator, bo, who is listed as a viewer too, and an admin, cy. Dee has no role.
// The demo plugin is installed too.
func serverWithWebUsers(t testing.TB) *Server {
	t.Helper()
	srv := New(shortDir(t), nil)
	manifest, err := os.ReadFile("../../plugins/web/plugin.json")
	Expect(err).NotTo(HaveOccurred())
	call := func(method string, args ...any) {
		t.Helper()
		raw := make([]json.RawMessage, len(args))
		for i, a := range args {
			raw[i], _ = json.Marshal(a)
		}
		if _, err := srv.RPC.Call(t.Context(), method, raw); err != nil {
			ginkgo.Fail(fmt.Sprintf("%s: %v", method, err))
		}
	}
	call("PluginService.InstallFile", writePluginArchive(t, string(manifest), nil))
	call("PluginService.InstallFile", writePluginArchive(t, demoManifest, nil))
	call("PluginService.SetSettings", "web", map[string]any{"viewers": []any{"vic", "bo"}, "operators": []any{"bo"}, "admins": []any{"cy"}})
	return srv
}

// forwardAs makes a call as the web plugin forwards it for the user.
func forwardAs(t testing.TB, srv *Server, user, method string) (json.RawMessage, error) {
	t.Helper()
	return srv.forwardCall(identity.WithCaller(t.Context(), identity.Web(user)), "web", method, nil)
}

var _ = ginkgo.Describe("Server permissions", func() {
	ginkgo.It("classify every method by role", func() {
		t := ginkgo.GinkgoTB()
		methods := New(t.TempDir(), nil).RPC.Methods()
		for _, m := range methods {
			if !readMethods.allows(m) && !operatorChanges.allows(m) && !slices.Contains(adminOnly, m) {
				ginkgo.Fail(fmt.Sprintf("%s is in no role: add it to readMethods or operatorChanges in roles.go, or to adminOnly here", m))
			}
		}
		// An entry that names no method is a typo or a method that was removed.
		for _, m := range slices.Concat(readMethods, adminOnly) {
			Expect(methods).To(ContainElement(m))
		}
	})

	ginkgo.It("restrict web logs to users who can stop the stream", func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := serverWithWebUsers(t)
		root := t.TempDir()
		Expect(config.WriteWorkspace(srv.Deps.AppDir, root)).To(Succeed())
		Expect(config.UpdateSettings(root, func(set *config.Settings) error {
			set.PutStack(config.Stack{ID: "dev", ComposeFiles: []string{filepath.Join(root, "compose.yml")}})
			return nil
		})).To(Succeed())
		const docker = `#!/bin/sh
case " $* " in
  *" --follow "*) echo streaming ;;
  *" --tail 300 "*) echo snapshot ;;
  *) exit 1 ;;
esac
`
		Expect(os.WriteFile(filepath.Join(root, "docker"), []byte(docker), 0o700)).To(Succeed())
		t.Setenv("PATH", root)
		for user, want := range map[string]string{"vic": "snapshot", "bo": "streaming", "cy": "streaming"} {
			ctx := identity.WithCaller(specCtx, identity.Web(user))
			raw, err := srv.forwardCall(ctx, "web", "StackService.Logs", []json.RawMessage{[]byte(`"dev"`), []byte(`"api"`)})
			Expect(err).NotTo(HaveOccurred())
			var job jobs.Info
			Expect(json.Unmarshal(raw, &job)).To(Succeed())
			result, err := srv.Deps.Jobs.Wait(ctx, job.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.Status).To(Equal(jobs.Succeeded))
			lines, err := srv.Deps.Jobs.Output(job.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.Join(lines, "\n")).To(ContainSubstring(want))
		}
	})

	// Calls with missing arguments must reach the dispatcher. Calls to disabled
	// or missing plugins must reach the plugin host.
	ginkgo.It("limit each role to its methods", func() {
		t := ginkgo.GinkgoTB()
		srv := serverWithWebUsers(t)
		for _, tc := range []struct {
			user, method string
			wantCode     int
		}{
			{"vic", "JobService.List", 0},
			{"vic", "ServerService.Info", 0},
			{"cy", "ServerService.Stop", rpc.CodeInvalidParams},
			{"cy", "StackService.Up", rpc.CodeInvalidParams},
			{"cy", "JobService.List", 0},
			{"cy", "deploy.Rollout", rpc.CodeMethodNotFound},
			{"cy", "demo.Poke", rpc.CodeNotRunning},
			{"bo", "StackService.Up", rpc.CodeInvalidParams}, // bo is a viewer too, and has the greater role
			{"bo", "OverlayService.Teardown", rpc.CodeInvalidParams},
			{"bo", "JobService.Cancel", rpc.CodeInvalidParams},
			{"bo", "JobService.List", 0},
			{"bo", "deploy.Rollout", rpc.CodeMethodNotFound},
			{"cy", "PluginService.EnsureDependencies", rpc.CodeInvalidParams},
			{"bo", "PluginService.EnsureDependencies", rpc.CodeNotAllowed},
			{"vic", "PluginService.EnsureDependencies", rpc.CodeNotAllowed},
			{"bo", "PluginService.Remove", rpc.CodeNotAllowed},
			{"bo", "ApprovalService.Decide", rpc.CodeNotAllowed},
			{"bo", "demo.Poke", rpc.CodeNotAllowed}, // a plugin method not marked readOnly is not an operator's
			{"bo", "demo.Peek", rpc.CodeNotRunning},
			{"vic", "demo.Peek", rpc.CodeNotRunning},
			{"vic", "demo.Poke", rpc.CodeNotAllowed},
			{"vic", "StackService.Up", rpc.CodeNotAllowed},
			{"vic", "JobService.Cancel", rpc.CodeNotAllowed},
			{"vic", "deploy.Rollout", rpc.CodeNotAllowed},
			{"vic", "FilesService.List", rpc.CodeNotAllowed},
			{"bo", "FilesService.List", rpc.CodeNotAllowed},
			{"cy", "FilesService.List", rpc.CodeInvalidParams},
			{"dee", "JobService.List", rpc.CodeNotAllowed},
			{"dee", "ServerService.Info", rpc.CodeNotAllowed},
		} {
			_, err := forwardAs(t, srv, tc.user, tc.method)
			if tc.wantCode == 0 && err == nil {
				continue
			}
			if e, ok := errors.AsType[*rpc.Error](err); !ok || e.Code != tc.wantCode {
				ginkgo.Fail(fmt.Sprintf("%s calling %s: got %v, want RPC code %d", tc.user, tc.method, err, tc.wantCode))
			}
		}
	})

	ginkgo.It("list methods available to the caller", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := serverWithWebUsers(t)
		out, err := forwardAs(t, srv, "bo", "ServerService.Permissions")
		Expect(err).NotTo(HaveOccurred())
		var got []string
		if err := json.Unmarshal(out, &got); err != nil || !slices.Equal(got, slices.Concat(readMethods, []string{"demo.Peek"}, operatorChanges)) {
			ginkgo.Fail(fmt.Sprintf("an operator's permissions = %v, %v", got, err))
		}
		// The app and the command line are not restricted.
		out, err = srv.RPC.Call(ctx, "ServerService.Permissions", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).To(Equal(`["*"]`))
	})

	ginkgo.It("audit only calls that change state", func() {
		t := ginkgo.GinkgoTB()
		srv := serverWithWebUsers(t)
		_, _ = forwardAs(t, srv, "bo", "JobService.List")
		_, _ = forwardAs(t, srv, "dee", "JobService.List")
		_, _ = forwardAs(t, srv, "vic", "demo.Peek")
		if entries, err := srv.tools.recentAudit(10); err != nil || len(entries) != 0 {
			ginkgo.Fail(fmt.Sprintf("reads were audited: %+v, %v", entries, err))
		}

		_, _ = forwardAs(t, srv, "bo", "JobService.Cancel")     // fails: no argument
		_, _ = forwardAs(t, srv, "bo", "demo.Poke")             // fails: not running
		_, _ = forwardAs(t, srv, "vic", "PluginService.Remove") // refused
		entries, err := srv.tools.recentAudit(10)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(3))
		for i, want := range []struct{ caller, tool string }{{"web:vic", "PluginService.Remove"}, {"web:bo", "demo.Poke"}, {"web:bo", "JobService.Cancel"}} {
			if e := entries[i]; e.Caller != want.caller || e.Tool != want.tool || e.Client != "web" || e.Result != approvals.ResultFailed {
				ginkgo.Fail(fmt.Sprintf("entry %d = %+v, want %+v", i, e, want))
			}
		}
	})

	// This spec checks the real manifests: what a viewer's permissions hold is
	// what the browser's can() shows.
	ginkgo.It("let viewers use first-party plugin reads", func() {
		t := ginkgo.GinkgoTB()
		srv := serverWithWebUsers(t)
		for _, file := range []string{"t3", "hello"} {
			manifest, err := os.ReadFile("../../plugins/" + file + "/plugin.json")
			Expect(err).NotTo(HaveOccurred())
			if _, _, err := srv.installedPlugins.InstallFile(writePluginArchive(t, string(manifest), nil), nil); err != nil {
				ginkgo.Fail(fmt.Sprint(err))
			}
		}
		out, err := forwardAs(t, srv, "vic", "ServerService.Permissions")
		Expect(err).NotTo(HaveOccurred())
		var got []string
		Expect(json.Unmarshal(out, &got)).To(Succeed())
		for method, want := range map[string]bool{"t3.Status": true, "hello.Greet": true, "t3.PendingCode": false, "t3.Options": false, "t3.Connect": false} {
			Expect(slices.Contains(got, method)).To(Equal(want))
		}
	})
})
