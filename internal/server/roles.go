package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/manifest"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/webaccess"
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
	"OverlayService.Share",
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
// the plugins whose card the dashboard draws (dashboardCards), excluding
// page-only reads. For a private card only its listed methods qualify. It
// does not depend on the role.
func dashboardAllowed(cards []*manifest.Manifest) allowList {
	allow := slices.Clone(webaccess.DashboardMethods)
	for _, m := range cards {
		private, isPrivate := webaccess.Private(m.ID)
		for _, method := range m.Methods {
			if method.ReadOnly && !method.ExcludeFromDashboard && (!isPrivate || slices.Contains(private.Methods, method.Name)) {
				allow = append(allow, method.Name)
			}
		}
	}
	return allow
}

// dashboardCards returns the manifests of the enabled plugins that put a card
// on the dashboard (the dashboard.card slot), leaving out a private card
// (webaccess.PrivateCards) unless web, the forwarding plugin's settings, turn
// its setting on.
func (s *Server) dashboardCards(web map[string]any) []*manifest.Manifest {
	installed, _ := s.installedPlugins.State()
	var cards []*manifest.Manifest
	for id, p := range installed {
		if !p.Enabled {
			continue
		}
		if private, ok := webaccess.Private(id); ok && web[private.Setting] != true {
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
func dashboardBundle(forwarder string, cards []*manifest.Manifest, args []json.RawMessage) bool {
	var id string
	if len(args) == 0 || json.Unmarshal(args[0], &id) != nil {
		return false
	}
	return id == forwarder || hasCard(cards, id)
}

func hasCard(cards []*manifest.Manifest, id string) bool {
	return slices.ContainsFunc(cards, func(m *manifest.Manifest) bool { return m.ID == id })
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
// it. It returns the call's context, which holds the methods the user may call
// and, in dashboard-only mode, the plugins whose cards they get.
func (s *Server) authorize(ctx context.Context, plugin, method string, args []json.RawMessage, reads allowList) (context.Context, error) {
	values, err := s.pluginSettings.Get(plugin)
	if err != nil {
		return nil, err
	}
	user := identity.CallerFrom(ctx).WebUser()
	roles := webaccess.Roles{Admins: names(values["admins"]), Operators: names(values["operators"]), Viewers: names(values["viewers"])}
	role := roles.Role(user)
	// A nil list allows everything, so a user with no role is refused first.
	allow := allowedTo(role, reads)
	// Dashboard-only mode narrows every role, an admin's too, to the dashboard.
	if dashboardOnly, _ := values["dashboardOnly"].(bool); dashboardOnly && role != "" {
		cards := s.dashboardCards(values)
		allow = dashboardAllowed(cards)
		bundle := method == "PluginService.Bundle" || method == "PluginService.Chunk"
		if !allow.allows(method) || bundle && !dashboardBundle(plugin, cards, args) {
			return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("Browsers get only the dashboard, so %s may not call %s", user, method)}
		}
		return context.WithValue(context.WithValue(ctx, allowedKey{}, allow), dashboardKey{}, cards), nil
	}
	if role == "" || !allow.allows(method) {
		who := user + " is a " + role
		if role == "" {
			who = user + " has no role"
		}
		return nil, &rpc.Error{Code: rpc.CodeNotAllowed, Message: fmt.Sprintf("%s, so may not call %s", who, method)}
	}
	return context.WithValue(ctx, allowedKey{}, allow), nil
}

type allowedKey struct{}

// dashboardKey holds, for a call in dashboard-only mode, the manifests of the
// plugins whose cards the dashboard draws.
type dashboardKey struct{}

// dashboardCardsOf reports, for a call in dashboard-only mode, the plugins
// whose cards the dashboard draws, and false for any other call.
func dashboardCardsOf(ctx context.Context) ([]*manifest.Manifest, bool) {
	cards, ok := ctx.Value(dashboardKey{}).([]*manifest.Manifest)
	return cards, ok
}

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
