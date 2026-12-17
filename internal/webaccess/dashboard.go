package webaccess

import (
	"regexp"
	"slices"
)

// The web plugin's dashboard-only mode gives browsers the dashboard and
// nothing else, to every web user whatever their role. The plugin and the core
// each enforce what is listed here, so a hole in one is not a hole in the
// other. Everything is on an allow list: a method or event the dashboard does
// not need is refused until someone adds it on purpose.

// DashboardMethods are the server methods the browser app makes to draw the
// dashboard and the cards of other plugins. All of them only read:
//
//   - ServerService.Permissions tells the app what its user may call;
//   - PluginService.List gives the placements to draw, and Bundle and Chunk the
//     plugins' UI code: the core lets these name only the forwarding plugin,
//     which draws the dashboard, and the plugins with a card;
//   - StatsService.Snapshot and Watch feed the host, stack and containers cards;
//   - StatsService.History, Health, Attention, DiskUsage, Endpoints, Running and
//     StacksOverview, and ActivityService.Recent, feed the graphs, the health,
//     attention, Docker disk, endpoints, what's running, all stacks and
//     timeline cards. They answer from the server's own background sampling.
//     Their arguments are a stack ID, a window or a limit, which the server
//     bounds: none of them can name a file, a service's log or a job's output;
//   - JobService.List feeds the recent jobs card.
//
// JobService.Output is left out: a job's output may hold secrets, and only the
// deploy card's last few lines of a rollout use it. So are every method that
// reads a log (StackService.Logs, PluginService.Logs): the dashboard shows no logs.
var DashboardMethods = []string{
	"ServerService.Permissions",
	"PluginService.List",
	"PluginService.Bundle",
	"PluginService.Chunk",
	"StatsService.Snapshot",
	"StatsService.Watch",
	"StatsService.History",
	"StatsService.Health",
	"StatsService.Attention",
	"StatsService.DiskUsage",
	"StatsService.Endpoints",
	"StatsService.Running",
	"StatsService.StacksOverview",
	"ActivityService.Recent",
	"JobService.List",
}

// DashboardEvents are the events the dashboard listens for: stats.sample
// (the stats cards), job:update (the jobs card and cards that follow a job),
// deploy.phase (the deploy card's phases) and activity.item (the timeline: a
// short message, IDs and a status, reviewed to hold no output or arguments). A
// plugin's card gets other plugins' events only when one is added here after a
// review of its payload.
var DashboardEvents = []string{"stats.sample", "job:update", "deploy.phase", "activity.item"}

// PrivateCard is a dashboard card that shows what may be private, so
// dashboard-only mode leaves it out until an admin turns on Setting, a boolean
// setting of the web plugin. Then browsers may load the card's plugin and call
// the methods in Methods that are readOnly, rather than every readOnly method
// of the plugin.
type PrivateCard struct {
	Plugin, Setting string
	Methods         []string
}

// PrivateCards are the cards dashboard-only mode leaves out by default. The
// git plugin's card shows the titles, branches and CI status of the
// workspace's pull requests, which for private repos may be confidential.
var PrivateCards = []PrivateCard{{Plugin: "git", Setting: "dashboardPullRequests", Methods: []string{"git.PullRequests"}}}

// Private returns the PrivateCards entry of a plugin, if it has one.
func Private(plugin string) (PrivateCard, bool) {
	i := slices.IndexFunc(PrivateCards, func(c PrivateCard) bool { return c.Plugin == plugin })
	if i < 0 {
		return PrivateCard{}, false
	}
	return PrivateCards[i], true
}

// DashboardMethod reports whether the server method is one the dashboard uses.
func DashboardMethod(method string) bool { return slices.Contains(DashboardMethods, method) }

// DashboardEvent reports whether a browser in dashboard-only mode may receive
// the event.
func DashboardEvent(name string) bool { return slices.Contains(DashboardEvents, name) }

// pluginMethod is the shape of a plugin's method, <id>.<Method>
// (docs/plugins/manifest.schema.json). The server's own are <Name>Service.<Method>.
var pluginMethod = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*\.[A-Z][A-Za-z0-9]*$`)

// IsPluginMethod reports whether a method name is a plugin's rather than the
// server's. Only the core, which has the manifests, can say whether the
// plugin's method is one a dashboard card may call.
func IsPluginMethod(method string) bool { return pluginMethod.MatchString(method) }
