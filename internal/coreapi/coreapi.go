// Package coreapi is the core API (docs/plugins/core-api.md): the methods a
// plugin's server part calls on the core, and the events the core sends it.
// They wrap the server's own services with types of their own, so the app's
// services can change without breaking plugins.
package coreapi

import (
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// API serves the core API to plugins.
type API struct {
	jobs     *jobs.Manager
	settings *settings.Store
	// workspace returns the workspace folder, where overlays are kept.
	workspace func() (string, error)
	openURL   func(url string) error
	// emit sends an event to every connected app.
	emit func(name string, data any)

	mu sync.Mutex
	// running holds the running jobs plugins started, by job ID.
	running map[string]pluginJob
}

// New returns the core API over the server's jobs, the plugins' settings and
// the workspace's overlays, with openURL, which asks the connected apps to
// open a page, and emit, which sends them an event.
func New(jobs *jobs.Manager, settings *settings.Store, workspace func() (string, error), openURL func(url string) error, emit func(name string, data any)) *API {
	return &API{jobs: jobs, settings: settings, workspace: workspace, openURL: openURL, emit: emit, running: map[string]pluginJob{}}
}

// Register serves the core API's methods on srv, which serves the plugins'
// streams with each one's caller in its context.
func (a *API) Register(srv *rpc.Server) {
	srv.Handle("settings.set", a.setSettings)
	srv.Handle("secrets.get", a.getSecret)
	srv.Handle("secrets.set", a.setSecret)
	srv.Handle("secrets.delete", a.deleteSecret)
	srv.Handle("annotations.get", a.getAnnotation)
	srv.Handle("annotations.set", a.setAnnotation)
	srv.Handle("annotations.delete", a.deleteAnnotation)
	srv.Handle("jobs.start", a.startJob)
	srv.Handle("jobs.log", a.jobs.Log)
	srv.Handle("jobs.finish", a.finishJob)
	srv.Handle("clients.openURL", a.openPage)
	srv.Handle("tools.list", a.listTools)
}

// openPage asks every connected app to open the page in the user's browser,
// since the server may be on another machine.
func (a *API) openPage(page string) error {
	if err := protocol.CheckPage(page); err != nil {
		return err
	}
	return a.openURL(page)
}
