package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/webaccess"
)

// Roles limit what a web user may call (design.md, "Web access and
// dashboard"). Each is an allow list in the format the command line's
// `restricted` uses. The web plugin's settings say which users have which role;
// the core enforces it in forwardCall, before any call is routed.

// readMethods are the server methods that change nothing. With the plugin
// methods whose manifests say readOnly (see reads), they are what a viewer may
// call, and the calls the audit log leaves out. Every server method must be
// here or in a role's list below: roles_test.go fails for one that is in none,
// so a new method is classified when it is added. FilesService.List changes
// nothing but shows any folder on the server, so it is left to admins, who
// pick the workspace and Compose files with it.
var readMethods = allowList{
	"ActivityService.Recent",
	"JobService.List",
	"JobService.Output",
	"ApprovalService.Pending",
	"OverlayService.List",
	"OverlayService.Orphans",
	"OverlayService.Preview",
	"OverlayService.PreviewTeardown",
	"OverlayService.PreviewTemporaryEnd",
	"PluginService.Available",
	"PluginService.Bundle",
	"PluginService.Chunk",
	"PluginService.Dependents",
	"PluginService.List",
	"PluginService.Logs",
	"PluginService.Settings",
	"ServerService.Info",
	"ServerService.Permissions",
	"SettingsService.ComposeProfiles",
	"SettingsService.DescribeFiles",
	"SettingsService.Get",
	"StackService.CheckReport",
	"StackService.Checkouts",
	"StackService.Gates",
	"StackService.Logs",
	"StackService.ServiceRepoStatus",
	"StackService.ServiceUpdates",
	"StackService.Services",
	"StackService.Status",
	"StackService.Strategies",
	"StackService.UnavailableStrategies",
	"StatsService.Attention",
	"StatsService.DiskUsage",
	"StatsService.Endpoints",
	"StatsService.Health",
	"StatsService.History",
	"StatsService.Running",
	"StatsService.Snapshot",
	"StatsService.StacksOverview",
	"StatsService.Watch",
	"WorkspaceService.EditorPath",
	"WorkspaceService.Inventory",
	"WorkspaceService.PreviewWorktreeRemoval",
	"WorkspaceService.RepoBranches",
	"WorkspaceService.RepoNames",
}

// operatorChanges are what an operator may call besides the read methods: the
// stacks, overlays and jobs, and the deploy plugin's methods.
var operatorChanges = allowList{"StackService.*", "OverlayService.*", "JobService.*", "deploy.*"}

// reads returns every method that changes nothing: readMethods and the methods
// the installed plugins mark readOnly. A plugin can only name its own methods
// (manifest validation), so it cannot make a server method a read. Plugins
// whose manifest cannot be read add nothing.
func (s *Server) reads() allowList {
	installed, _ := s.installedPlugins.State()
	reads := slices.Clone(readMethods)
	for id, p := range installed {
		m, err := s.installedPlugins.Manifest(id, p.Version)
		if err != nil {
			continue
		}
		for _, method := range m.Methods {
			if method.ReadOnly {
				reads = append(reads, method.Name)
			}
		}
	}
	return reads
}

// dashboardAllowed returns what a web user may call while the web plugin is in
// dashboard-only mode: webaccess.DashboardMethods, and the readOnly methods of
// the enabled plugins that put a card on the dashboard (the dashboard.card
// slot), which are what those cards call. It does not depend on the role.
func (s *Server) dashboardAllowed() allowList {
	allow := slices.Clone(webaccess.DashboardMethods)
	for _, m := range s.dashboardCards() {
		for _, method := range m.Methods {
			if method.ReadOnly {
				allow = append(allow, method.Name)
			}
		}
	}
	return allow
}

// dashboardCards returns the manifests of the enabled plugins that put a card
// on the dashboard (the dashboard.card slot).
func (s *Server) dashboardCards() []*manifest.Manifest {
	installed, _ := s.installedPlugins.State()
	var cards []*manifest.Manifest
	for id, p := range installed {
		if !p.Enabled {
			continue
		}
		m, err := s.installedPlugins.Manifest(id, p.Version)
		if err == nil && m.UI != nil && slices.ContainsFunc(m.UI.Placements, func(pl manifest.Placement) bool { return pl.Slot == "dashboard.card" }) {
			cards = append(cards, m)
		}
	}
	return cards
}

// dashboardBundle reports whether a browser in dashboard-only mode may load
// the UI of the plugin a PluginService.Bundle or Chunk call names: the
// forwarding plugin's own, which draws the dashboard, or a card's plugin.
func (s *Server) dashboardBundle(forwarder string, args []json.RawMessage) bool {
	var id string
	if len(args) == 0 || json.Unmarshal(args[0], &id) != nil {
		return false
	}
	return id == forwarder || slices.ContainsFunc(s.dashboardCards(), func(m *manifest.Manifest) bool { return m.ID == id })
}

// allowedTo returns the methods a role allows. An admin may call anything,
// including approvals and plugin management.
func allowedTo(role string, reads allowList) allowList {
	switch role {
	case "viewer":
		return reads
	case "operator":
		return slices.Concat(reads, operatorChanges)
	case "admin":
		return allowList{"*"}
	}
	return nil
}

// authorize checks that the web user, whose call a plugin forwarded, may make
// it. It returns the methods the user may call, for the call's context.
func (s *Server) authorize(plugin, user, method string, args []json.RawMessage, reads allowList) (allowList, error) {
	values, err := s.pluginSettings.Get(plugin)
	if err != nil {
		return nil, err
	}
	roles := webaccess.Roles{Admins: names(values["admins"]), Operators: names(values["operators"]), Viewers: names(values["viewers"])}
	role := roles.Role(user)
	// A nil list allows everything, so a user with no role is refused first.
	allow := allowedTo(role, reads)
	// Dashboard-only mode narrows every role, an admin's too, to the dashboard.
	if dashboardOnly, _ := values["dashboardOnly"].(bool); dashboardOnly && role != "" {
		allow = s.dashboardAllowed()
		bundle := method == "PluginService.Bundle" || method == "PluginService.Chunk"
		if !allow.allows(method) || bundle && !s.dashboardBundle(plugin, args) {
			return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("Browsers get only the dashboard, so %s may not call %s", user, method)}
		}
		return allow, nil
	}
	if role == "" || !allow.allows(method) {
		who := user + " is a " + role
		if role == "" {
			who = user + " has no role"
		}
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s, so may not call %s", who, method)}
	}
	return allow, nil
}

type allowedKey struct{}

// Permissions returns the method patterns the caller may use, so a client can
// hide what it cannot. A web user gets their role's list; the app and the
// command line may call anything.
func (s *ServerService) Permissions(ctx context.Context) []string {
	return permissions(ctx)
}

func permissions(ctx context.Context) allowList {
	if allow, ok := ctx.Value(allowedKey{}).(allowList); ok {
		return allow
	}
	return allowList{"*"}
}

// names reads a list of user names from the web plugin's settings, which the
// settings schema keeps to strings.
func names(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if name, ok := item.(string); ok {
			out = append(out, name)
		}
	}
	return out
}
