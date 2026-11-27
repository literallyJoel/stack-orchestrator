package server

import (
	"context"
	"errors"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

const requestTimeout = 60 * time.Second

type Deps struct {
	Fetches  workspace.Fetcher
	overlays overlayOperations
	// AppDir is the app's own settings folder.
	AppDir string
	Jobs   *jobs.Manager
	// Emit sends an event to every connected client.
	Emit func(name string, data any)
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
	return d.settingsChanged(config.UpdateSettings(root, update))
}
