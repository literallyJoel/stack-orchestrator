package server

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/approvals"
	"github.com/literallyJoel/stack-orchestrator/internal/checks"
	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/strategy"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

const requestTimeout = 60 * time.Second

type Deps struct {
	Fetches   workspace.Fetcher
	overlays  overlayOperations
	approvals approvals.Broker
	auditOnce sync.Once
	auditLog  *approvals.AuditLog
	// annotations stores the overlay annotations the core writes for plugins.
	annotations *coreapi.API
	// plugins are the running plugins whose gates operations run.
	plugins gates.Plugins
	// swaps are the swap strategies' swaps running in stack operations.
	swaps strategy.Swaps
	// AppDir is the app's own config folder: the workspace it uses, and its
	// agent and MCP settings.
	AppDir string
	Jobs   *jobs.Manager
	Checks *checks.Manager
	// Emit sends an event to every connected client.
	Emit func(name string, data any)
	// activity is the log behind the dashboard's timeline, and monitor the
	// background sampling that fills the dashboard's other reads.
	activity     *activity.Log
	monitor      *Monitor
	runningCache runningCache
	// overviews holds the latest repos.overview.
	overviews overviewCache
}

// note adds an item to the activity log, which some tests leave out.
func (d *Deps) note(it activity.Item) {
	if d.activity != nil {
		d.activity.Add(it)
	}
}

// OpenURL asks the connected clients to open a page in the user's browser.
func (d *Deps) OpenURL(url string) error {
	d.emit(OpenURLEvent, url)
	return nil
}

func (d *Deps) emit(name string, data any) {
	if d.Emit != nil {
		d.Emit(name, data)
	}
}

// startNotified starts a job whose clients show a desktop notification when it
// finishes, titled success when it worked.
func (d *Deps) startNotified(title, success string, fn jobs.Func) jobs.Info {
	return d.Jobs.StartWithCompletion(title, fn, func(info jobs.Info) {
		d.emit(JobDoneEvent, JobDone{Job: info, Title: success})
	})
}

// runGates runs the plugins' gates at a point (gates.Func). Without a plugin
// host, as in some tests, there are none.
func (d *Deps) runGates(ctx context.Context, stack config.Stack, point string, services []string, log func(string)) error {
	if d.plugins == nil {
		return nil
	}
	return gates.Run(ctx, d.plugins, stack, point, services, log)
}

func (d *Deps) root() (string, error) {
	root, err := config.ReadWorkspace(d.AppDir)
	if err != nil {
		return "", err
	}
	if root == "" {
		return "", errors.New("choose a workspace folder in Settings first")
	}
	return root, nil
}

func (d *Deps) settings() (string, config.Settings, error) {
	root, err := d.root()
	if err != nil {
		return "", config.Settings{}, err
	}
	set, err := config.LoadSettings(root)
	return root, set, err
}

var errNoActiveStack = errors.New("no stack is active")

// Tools and stats accept an omitted stack. Resolve it against the settings
// that will supply the runtime, even if the active workspace changes.
func (d *Deps) stackOrActive(id string) (string, config.Settings, config.Stack, error) {
	root, set, err := d.settings()
	if err != nil {
		return "", set, config.Stack{}, err
	}
	id = cmp.Or(id, set.ActiveStackID)
	if id == "" {
		return root, set, config.Stack{}, errNoActiveStack
	}
	stack, err := set.FindStack(id)
	return root, set, stack, err
}

type running struct {
	root    string
	stack   config.Stack
	overlay *config.Overlay
}

func (d *Deps) running(id string) (running, error) {
	root, set, err := d.settings()
	if err != nil {
		return running{}, err
	}
	st, err := set.FindStack(id)
	if err != nil {
		return running{}, err
	}
	return stackRuntime(root, set, st)
}

func stackRuntime(root string, set config.Settings, st config.Stack) (running, error) {
	o, err := set.ActiveOverlay(st.ID)
	return running{root: root, stack: st, overlay: o}, err
}

// stackProject returns the stack's compose project as it runs now.
func (d *Deps) stackProject(ctx context.Context, id string) (compose.Project, error) {
	r, err := d.running(id)
	if err != nil {
		return compose.Project{}, err
	}
	return r.prepare(ctx)
}

func (r running) prepare(ctx context.Context) (compose.Project, error) {
	if r.overlay != nil {
		return overlay.Running(ctx, r.root, r.stack, *r.overlay)
	}
	return overlay.PrepareBase(ctx, r.root, r.stack)
}

func requestContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), requestTimeout)
}

func (d *Deps) settingsChanged(err error) error {
	if err == nil {
		d.emit(ConfigChangedEvent, true)
	}
	return err
}

func (d *Deps) updateSettings(root string, update func(*config.Settings) error) error {
	var selectionChanged bool
	err := config.UpdateSettings(root, func(set *config.Settings) error {
		stack, overlay := set.ActiveStackID, set.ActiveOverlayID
		if err := update(set); err != nil {
			return err
		}
		selectionChanged = stack != set.ActiveStackID || overlay != set.ActiveOverlayID
		return nil
	})
	if err == nil && selectionChanged {
		d.approvals.Invalidate()
	}
	return d.settingsChanged(err)
}
