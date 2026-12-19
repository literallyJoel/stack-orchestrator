package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// dashboardOnlyServer is serverWithWebUsers with the deploy plugin, whose
// manifest has a dashboard card and readOnly methods, and the web plugin in
// dashboard-only mode.
func dashboardOnlyServer(t testing.TB, dashboardOnly bool) *Server {
	t.Helper()
	srv := serverWithWebUsers(t)
	manifest, err := os.ReadFile("../../plugins/deploy/plugin.json")
	Expect(err).NotTo(HaveOccurred())
	if _, _, err := srv.installedPlugins.InstallFile(writePluginArchive(t, string(manifest), nil), nil); err != nil {
		ginkgo.Fail(fmt.Sprint(err))
	}
	Expect(srv.installedPlugins.SetEnabled("deploy", true)).To(Succeed())
	raw, _ := json.Marshal([]any{"web", map[string]any{
		"viewers": []any{"vic"}, "operators": []any{"bo"}, "admins": []any{"cy"}, "dashboardOnly": dashboardOnly,
	}})
	var args []json.RawMessage
	_ = json.Unmarshal(raw, &args)
	Expect(srv.RPC.Call(t.Context(), "PluginService.SetSettings", args)).Error().NotTo(HaveOccurred())
	return srv
}

func isRefused(err error) bool {
	e, ok := errors.AsType[*rpc.Error](err)
	return ok && e.Code == rpc.CodeNotAllowed
}

var _ = ginkgo.Describe("Dashboard-only access", func() {
	ginkgo.It("limits every role to dashboard methods", func() {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		// A refusal is CodeNotAllowed; a call that is let through reaches the
		// dispatcher, which fails on the missing arguments or a plugin that is not
		// running, or answers.
		for _, user := range []string{"vic", "bo", "cy"} {
			for _, method := range []string{
				"StatsService.Snapshot", "StatsService.Watch", "JobService.List", "PluginService.List", "ServerService.Permissions",
				"StatsService.History", "StatsService.Health", "StatsService.Attention", "StatsService.DiskUsage", "StatsService.Endpoints",
				"StatsService.Running", "StatsService.StacksOverview", "ActivityService.Recent",
				"deploy.Status", "deploy.Overview", "deploy.History", // readOnly methods of a plugin with a dashboard card
			} {
				if _, err := forwardAs(t, srv, user, method); isRefused(err) {
					ginkgo.Fail(fmt.Sprintf("%s was refused calling %s: %v", user, method, err))
				}
			}
			for _, method := range []string{
				"StackService.Up", "StackService.Status", "SettingsService.Get", "JobService.Output", "JobService.Cancel",
				"OverlayService.List", "WorkspaceService.Inventory", "ServerService.Info", "PluginService.Settings",
				"PluginService.SetSettings", "PluginService.Remove", "FilesService.List", "ServerService.Stop",
				// Nothing that reads a log, a job's output or a checkout is on the dashboard.
				"StackService.Logs", "PluginService.Logs", "StackService.Checkouts", "StackService.Services", "StackService.ServiceRepoStatus",
				"SettingsService.DescribeFiles", "SettingsService.ComposeProfiles",
				"deploy.Rollout", "deploy.Rollback", // changes something
				"demo.Peek", // readOnly, but demo has no dashboard card
			} {
				if _, err := forwardAs(t, srv, user, method); !isRefused(err) {
					ginkgo.Fail(fmt.Sprintf("%s was not refused calling %s: %v", user, method, err))
				}
			}
		}
		if _, err := forwardAs(t, srv, "dee", "JobService.List"); !isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("a user with no role was not refused: %v", err))
		}
	})

	// This spec installs the git plugin, whose pull requests card is private
	// (webaccess.PrivateCards).
	ginkgo.It("hides private cards until allowed by an administrator", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		manifest, err := os.ReadFile("../../plugins/git/plugin.json")
		Expect(err).NotTo(HaveOccurred())
		if _, _, err := srv.installedPlugins.InstallFile(writePluginArchive(t, string(manifest), nil), nil); err != nil {
			ginkgo.Fail(fmt.Sprint(err))
		}
		Expect(srv.installedPlugins.SetEnabled("git", true)).To(Succeed())
		cards := func() []string {
			t.Helper()
			out, err := forwardAs(t, srv, "vic", "PluginService.List")
			Expect(err).NotTo(HaveOccurred())
			var list []PluginInfo
			Expect(json.Unmarshal(out, &list)).To(Succeed())
			var ids []string
			for _, p := range list {
				for _, pl := range p.Placements {
					if pl.Slot == "dashboard.card" {
						ids = append(ids, p.ID)
					}
				}
			}
			return ids
		}
		bundle := func() error {
			_, err := srv.forwardCall(identity.WithCaller(ctx, identity.Web("vic")), "web", "PluginService.Bundle", []json.RawMessage{json.RawMessage(`"git"`)})
			return err
		}

		if got := cards(); !slices.Equal(got, []string{"deploy"}) {
			ginkgo.Fail(fmt.Sprintf("cards by default = %v, want only deploy's", got))
		}
		if err := bundle(); !isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("the git UI loaded by default: %v", err))
		}
		if _, err := forwardAs(t, srv, "cy", "git.PullRequests"); !isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("git.PullRequests was not refused by default: %v", err))
		}

		raw, _ := json.Marshal([]any{"web", map[string]any{"viewers": []any{"vic"}, "admins": []any{"cy"}, "dashboardOnly": true, "dashboardPullRequests": true}})
		var args []json.RawMessage
		_ = json.Unmarshal(raw, &args)
		Expect(srv.RPC.Call(ctx, "PluginService.SetSettings", args)).Error().NotTo(HaveOccurred())
		if got := cards(); !slices.Equal(got, []string{"deploy", "git"}) {
			ginkgo.Fail(fmt.Sprintf("cards once allowed = %v, want deploy's and git's", got))
		}
		if err := bundle(); isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("the git UI was refused once allowed: %v", err))
		}
		if _, err := forwardAs(t, srv, "vic", "git.PullRequests"); isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("git.PullRequests was refused once allowed: %v", err))
		}
		// Only the card's method: the plugin's other reads show paths, commits and files.
		for _, method := range []string{"git.Overview", "git.Changes", "git.FetchAll"} {
			if _, err := forwardAs(t, srv, "cy", method); !isRefused(err) {
				ginkgo.Fail(fmt.Sprintf("%s was not refused: %v", method, err))
			}
		}
	})

	ginkgo.It("gives all roles the same permissions", func() {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		var want []string
		for _, user := range []string{"vic", "bo", "cy"} {
			out, err := forwardAs(t, srv, user, "ServerService.Permissions")
			Expect(err).NotTo(HaveOccurred())
			var got []string
			Expect(json.Unmarshal(out, &got)).To(Succeed())
			if want == nil {
				want = got
			}
			Expect(slices.Equal(got, want)).To(BeTrue())
		}
		for _, m := range webaccess.DashboardMethods {
			Expect(want).To(ContainElement(m))
		}
		for _, m := range []string{"deploy.Status", "deploy.Overview", "deploy.History"} {
			Expect(want).To(ContainElement(m))
		}
		for _, m := range want {
			Expect(m).NotTo(Equal("*"))
			Expect(m).NotTo(Equal("deploy.*"))
			Expect(m).NotTo(Equal("demo.Peek"))
			Expect(m).NotTo(Equal("deploy.Rollback"))
		}
	})

	ginkgo.It("excludes methods of disabled plugins", func() {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		Expect(srv.installedPlugins.SetEnabled("deploy", false)).To(Succeed())
		if _, err := forwardAs(t, srv, "cy", "deploy.Status"); !isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("a disabled plugin's card method was not refused: %v", err))
		}
	})

	ginkgo.It("preserves role permissions when unrestricted", func() {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, false)
		for _, tc := range []struct {
			user, method string
			refused      bool
		}{
			{"cy", "StackService.Up", false},
			{"cy", "SettingsService.Get", false},
			{"cy", "JobService.Output", false},
			{"bo", "StackService.Up", false},
			{"bo", "ServerService.Info", false},
			{"vic", "SettingsService.Get", false},
			{"vic", "StackService.Up", true},
			{"vic", "demo.Peek", false},
			{"bo", "PluginService.Remove", true},
		} {
			if _, err := forwardAs(t, srv, tc.user, tc.method); isRefused(err) != tc.refused {
				ginkgo.Fail(fmt.Sprintf("%s calling %s: refused = %v, want %v (%v)", tc.user, tc.method, isRefused(err), tc.refused, err))
			}
		}
	})

	ginkgo.It("loads only dashboard and card bundles", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		call := func(method, id string) error {
			raw, _ := json.Marshal(id)
			_, err := srv.forwardCall(identity.WithCaller(ctx, identity.Web("cy")), "web", method, []json.RawMessage{raw})
			return err
		}
		for _, method := range []string{"PluginService.Bundle", "PluginService.Chunk"} {
			// The forwarding plugin draws the dashboard, and deploy has a card.
			for _, id := range []string{"web", "deploy"} {
				if err := call(method, id); isRefused(err) {
					ginkgo.Fail(fmt.Sprintf("%s of %s was refused: %v", method, id, err))
				}
			}
			if err := call(method, "agents"); !isRefused(err) {
				ginkgo.Fail(fmt.Sprintf("%s of a plugin with no dashboard card = %v, want it refused", method, err))
			}
			if _, err := forwardAs(t, srv, "cy", method); !isRefused(err) {
				ginkgo.Fail(fmt.Sprintf("%s naming no plugin = %v, want it refused", method, err))
			}
		}
		// Outside dashboard-only mode an admin loads any plugin's UI.
		if _, err := dashboardOnlyServer(t, false).forwardCall(identity.WithCaller(ctx, identity.Web("cy")), "web", "PluginService.Bundle", []json.RawMessage{json.RawMessage(`"agents"`)}); isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("full mode refused an admin's Bundle: %v", err))
		}
	})

	ginkgo.It("allows read-only dashboard methods", func() {
		for _, m := range webaccess.DashboardMethods {
			Expect(readMethods.allows(m)).To(BeTrue())
		}
	})

	// This spec calls each new read with arguments meant to widen it, as a
	// dashboard-only browser could.
	ginkgo.It("bounds arguments for new reads", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		srv := dashboardOnlyServer(t, true)
		call := func(method string, args ...any) error {
			raw := make([]json.RawMessage, len(args))
			for i, a := range args {
				raw[i], _ = json.Marshal(a)
			}
			_, err := srv.forwardCall(identity.WithCaller(ctx, identity.Web("cy")), "web", method, raw)
			return err
		}
		// Reads of any stack are what the dashboard is for, and need a workspace:
		// the error is the missing workspace, never a refusal.
		for _, tc := range []struct {
			method string
			args   []any
		}{
			{"StatsService.History", []any{"../../etc", -1}},
			{"StatsService.History", []any{"", 1 << 60}},
			{"StatsService.Health", []any{"x\x00"}},
			{"StatsService.Endpoints", []any{"../x"}},
			{"StatsService.Running", []any{"../../.."}},
			{"ActivityService.Recent", []any{1 << 40}},
			{"ActivityService.Recent", []any{-5}},
		} {
			if err := call(tc.method, tc.args...); isRefused(err) {
				ginkgo.Fail(fmt.Sprintf("%s %v was refused: %v", tc.method, tc.args, err))
			}
		}
		// A stack ID is only looked up among the workspace's stacks: a path is not one.
		Expect(call("StatsService.Running", "../../..")).To(HaveOccurred(), "a path was taken for a stack")
		// Arguments of the other methods cannot name a log or a service: they have none.
		if err := call("StatsService.Attention", "web", "tail"); err != nil && isRefused(err) {
			ginkgo.Fail(fmt.Sprintf("extra arguments were refused instead of ignored: %v", err))
		}
	})
})
