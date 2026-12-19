// Package host runs one part of each enabled plugin and keeps it running
// (docs/plugins/protocol.md): it starts each one with its own socket and launch
// token, checks its handshake, restarts it after a crash with backoff, and
// broadcasts its state. The server runs the server parts, and the desktop app
// the desktop parts, each over its own store.
package host

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/settings"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/store"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// StateEvent is broadcast to apps whenever a plugin's state changes, with a
// Status as its data.
const StateEvent = "plugin.state"

type State string

const (
	Starting     State = "starting"
	Running      State = "running"
	Crashed      State = "crashed"
	Stopped      State = "stopped"
	Incompatible State = "incompatible"
)

// Status includes an optional warning while a plugin is running.
type Status struct {
	Plugin  string `json:"plugin"`
	State   State  `json:"state"`
	Message string `json:"message,omitempty"`
}

// Part is the part of each plugin a supervisor runs.
type Part int

const (
	// ServerPart is the manifest's server, run by the server.
	ServerPart Part = iota
	// DesktopPart is the manifest's desktop, run by the desktop app.
	DesktopPart
)

// of returns the plugin's part, or nil when it has none.
func (p Part) of(m *manifest.Manifest) *manifest.Part {
	if p == DesktopPart {
		return m.Desktop
	}
	return m.Server
}

// methods are the plugin's methods this part serves.
func (p Part) methods(m *manifest.Manifest) []manifest.Method {
	if p == DesktopPart {
		if m.Desktop == nil {
			return nil
		}
		return m.Desktop.Methods
	}
	return m.Methods
}

// The release workflow reads this file when publishing the desktop installer.
//
//go:embed desktop-api.version
var desktopAPI string

// provides holds the versions of the contracts this core implements, from the
// specs in docs/plugins.
var provides = manifest.Contracts{Protocol: protocol.Version, CoreAPI: "0.1.4", UISDK: "0.1.1", DesktopAPI: strings.TrimSpace(desktopAPI)}

// provides returns the contracts this part's host offers: the server the core
// API, and the desktop app the desktop API.
func (p Part) provides() manifest.Contracts {
	c := provides
	if p == DesktopPart {
		c.CoreAPI = ""
	} else {
		c.DesktopAPI = ""
	}
	return c
}

// LogLimit is how many log lines are kept per plugin.
const LogLimit = 1000

// logRing keeps the last LogLimit lines written to it, one per write.
type logRing struct {
	mu    sync.Mutex
	lines []string
}

func (r *logRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, strings.TrimSuffix(string(p), "\n"))
	if extra := len(r.lines) - LogLimit; extra > 0 {
		r.lines = slices.Delete(r.lines, 0, extra)
	}
	return len(p), nil
}

func (r *logRing) last(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lines[len(r.lines)-min(max(n, 0), len(r.lines)):])
}

// timing holds the protocol's time limits, which tests shorten.
type timing struct {
	handshake     time.Duration // from starting the process to its handshake
	ready         time.Duration // from starting the process to $/ready
	healthEvery   time.Duration
	healthTimeout time.Duration
	stop          time.Duration // from $/stop, or the stream closing, to exiting
	backoffMin    time.Duration
	backoffMax    time.Duration
	backoffReset  time.Duration // running this long restarts the backoff
}

var protocolTiming = timing{
	handshake:     10 * time.Second,
	ready:         30 * time.Second,
	healthEvery:   30 * time.Second,
	healthTimeout: 10 * time.Second,
	stop:          10 * time.Second,
	backoffMin:    time.Second,
	backoffMax:    time.Minute,
	backoffReset:  5 * time.Minute,
}

// Supervisor runs the enabled plugins in a store.
type Supervisor struct {
	appDir   string
	part     Part
	store    *store.Store
	settings *settings.Store
	picks    Picks
	emit     func(name string, data any)
	log      *slog.Logger
	// api serves the plugins' calls to the core.
	api    *rpc.Server
	timing timing
	// featuresMu orders telling plugins of their features.
	featuresMu sync.Mutex

	mu sync.Mutex
	// Required plugins always run on the server, including for a desktop part.
	available map[string]bool
	changed   chan struct{}
	plugins   map[string]*supervised
	status    map[string]Status   // each started plugin's latest state
	live      map[string]*live    // the plugins that are running
	logs      map[string]*logRing // each started plugin's recent log lines
}

// supervised is a plugin the supervisor has started and not yet stopped.
type supervised struct {
	initial  chan struct{} // first attempt has run, failed, or paused for a dependency
	required []string
	pause    context.CancelFunc // cancels only this attempt when a requirement stops
	stop     context.CancelFunc
	done     chan struct{}
}

// New returns a supervisor that runs part of the plugins in st, which gives
// each its settings, routes exclusive extension points to the user's picks,
// and broadcasts their states with emit. Each plugin's socket, run folder and
// data folder are under appDir. Nothing starts until Start or Enable.
func New(appDir string, part Part, st *store.Store, settings *settings.Store, picks Picks, emit func(name string, data any)) *Supervisor {
	s := &Supervisor{
		appDir:    appDir,
		part:      part,
		store:     st,
		settings:  settings,
		picks:     picks,
		emit:      emit,
		log:       slog.Default(),
		api:       rpc.NewServer(nil),
		timing:    protocolTiming,
		available: map[string]bool{},
		changed:   make(chan struct{}),
		plugins:   map[string]*supervised{},
		status:    map[string]Status{},
		live:      map[string]*live{},
		logs:      map[string]*logRing{},
	}
	s.api.Forward(s.Call)
	s.api.Handle("points.contributors", s.contributors)
	s.api.Handle("points.call", s.callContributor)
	if part == ServerPart {
		s.api.Handle("plugins.state", s.dependencyStates)
		s.api.Handle("plugins.features", s.ownFeatures)
	}
	return s
}

// API serves the plugins' calls to the core, each with the plugin as its
// caller (identity.CallerFrom). The core API registers its methods on it.
func (s *Supervisor) API() *rpc.Server { return s.api }

// runDir holds each plugin's socket and the folder it runs in.
func (s *Supervisor) runDir() string { return filepath.Join(s.appDir, "run", "plugins") }

// Start starts every enabled plugin.
func (s *Supervisor) Start() {
	st, err := s.store.State()
	if err != nil {
		s.log.Error("Plugins not started", "err", err)
		return
	}
	for id, p := range st {
		if p.Enabled {
			s.start(id, p.Version)
		}
	}
}

// Enable turns the plugin on and starts it.
func (s *Supervisor) Enable(id string) error {
	if err := s.store.SetEnabled(id, true); err != nil {
		return err
	}
	st, err := s.store.State()
	if err != nil {
		return err
	}
	s.start(id, st[id].Version)
	return nil
}

// Disable turns the plugin off, and returns once it has stopped.
func (s *Supervisor) Disable(id string) error {
	if err := s.store.SetEnabled(id, false); err != nil {
		return err
	}
	s.stop(id)
	return nil
}

// Restart stops an enabled plugin and starts it again on its current version,
// leaving it enabled throughout. A disabled plugin stays off.
func (s *Supervisor) Restart(id string) error {
	st, err := s.store.State()
	if err != nil {
		return err
	}
	if !st[id].Enabled {
		// A new installation changes the reason a feature is off.
		s.sendFeatures()
		return nil
	}
	s.stop(id)
	s.start(id, st[id].Version)
	return nil
}

// Remove stops the plugin and removes its working directory, data and
// installed versions before notifying plugins that depend on it.
func (s *Supervisor) Remove(id string) error {
	s.stop(id)
	if err := errors.Join(os.RemoveAll(filepath.Join(s.runDir(), id)), os.RemoveAll(protocol.DataDir(s.appDir, id))); err != nil {
		return err
	}
	if err := s.store.Remove(id); err != nil {
		return err
	}
	s.sendFeatures()
	return nil
}

// States returns the latest state of every plugin that has been started since
// the server began.
func (s *Supervisor) States() map[string]Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.status)
}

// Logs returns the last n lines the plugin wrote, up to the 1,000 kept.
func (s *Supervisor) Logs(id string, n int) []string {
	s.mu.Lock()
	ring := s.logs[id]
	s.mu.Unlock()
	if ring == nil {
		return nil
	}
	return ring.last(n)
}

// Incompatibilities says why this side cannot run the plugin, or returns
// nothing when it can.
func (s *Supervisor) Incompatibilities(m *manifest.Manifest) []string {
	return m.Compatible(s.part.provides())
}

// Stop stops every plugin for the server's shutdown, leaving them enabled.
func (s *Supervisor) Stop() {
	s.mu.Lock()
	ids := slices.Collect(maps.Keys(s.plugins))
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() { s.stop(id) })
	}
	wg.Wait()
}

func (s *Supervisor) start(id, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.plugins[id]; ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &supervised{stop: cancel, initial: make(chan struct{}), done: make(chan struct{})}
	s.plugins[id] = p
	go func() {
		defer close(p.done)
		s.supervise(ctx, p, id, version)
	}()
}

// WaitForStart lets a caller that needs one plugin immediately after startup
// wait for its first result. Missing or disabled plugins and retries never
// hold up the caller. The subsequent lookup reports availability as usual.
func (s *Supervisor) WaitForStart(ctx context.Context, id string) error {
	s.mu.Lock()
	p := s.plugins[id]
	s.mu.Unlock()
	if p == nil {
		return nil
	}
	select {
	case <-p.initial:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Supervisor) stop(id string) {
	s.mu.Lock()
	p, ok := s.plugins[id]
	delete(s.plugins, id)
	s.mu.Unlock()
	if ok {
		p.stop()
		<-p.done
	}
}

// ServerPlugins updates the desktop host when the connected server changes
// its running plugins. Disconnecting clears all requirements at once.
func (s *Supervisor) ServerPlugins(running map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.available {
		if !running[id] {
			s.setAvailable(id, false)
		}
	}
	for id, on := range running {
		s.setAvailable(id, on)
	}
}

// setAvailable runs under mu. Pausing leaves the user's enabled choice intact.
func (s *Supervisor) setAvailable(id string, running bool) {
	if s.available[id] == running {
		return
	}
	if running {
		s.available[id] = true
	} else {
		delete(s.available, id)
		for _, p := range s.plugins {
			if p.pause != nil && slices.Contains(p.required, id) {
				p.pause()
			}
		}
	}
	close(s.changed)
	s.changed = make(chan struct{})
}

// Check readiness and register cancellation under the same lock so a
// dependency cannot disappear between the check and starting the process.
func (s *Supervisor) waitForDependencies(ctx context.Context, p *supervised, required []string, set func(State, error)) (context.Context, context.CancelFunc) {
	var waiting string
	for {
		s.mu.Lock()
		missing := slices.IndexFunc(required, func(id string) bool { return !s.available[id] })
		if missing == -1 || ctx.Err() != nil {
			attempt, cancel := context.WithCancel(ctx)
			p.required, p.pause = required, cancel
			s.mu.Unlock()
			return attempt, cancel
		}
		changed := s.changed
		s.mu.Unlock()
		if waiting != required[missing] {
			waiting = required[missing]
			set(Stopped, fmt.Errorf("waiting for %s to run on the server", waiting))
		}
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}

func (s *Supervisor) publishStatus(st Status) {
	s.mu.Lock()
	s.status[st.Plugin] = st
	s.mu.Unlock()
	s.emit(StateEvent, st)
}

// supervise runs the plugin until ctx ends, restarting it after each crash.
func (s *Supervisor) supervise(ctx context.Context, p *supervised, id, version string) {
	finishStart := sync.OnceFunc(func() { close(p.initial) })
	defer finishStart() // no process for this side
	ring := s.logRing(id)
	// The server's log gets every line with the plugin's ID; the ring, which is
	// for that plugin's page, does not need it.
	log := slog.New(slog.NewMultiHandler(s.log.With("plugin", id).Handler(), slog.NewTextHandler(ring, nil)))
	set := func(state State, err error) {
		st := Status{Plugin: id, State: state}
		if err != nil {
			st.Message = err.Error()
			log.Warn("Plugin "+string(state), "err", err)
		} else {
			log.Info("Plugin " + string(state))
		}
		s.publishStatus(st)
		if state != Starting {
			finishStart()
		}
		s.sendFeatures()
	}

	dir := filepath.Join(s.runDir(), id)
	m, err := s.prepare(id, version, dir)
	if err != nil {
		set(Incompatible, err)
		return
	}
	if s.part.of(m) == nil {
		return // the plugin has no process for this side to run
	}
	delay := s.timing.backoffMin
	for {
		attempt, cancel := s.waitForDependencies(ctx, p, manifest.IDs(m.Dependencies.Required), set)
		if ctx.Err() != nil {
			cancel()
			set(Stopped, nil)
			return
		}
		set(Starting, nil)
		var up time.Time
		err := s.run(attempt, log, m, dir, func() {
			up = time.Now()
			set(Running, nil)
		})
		paused := attempt.Err() != nil
		cancel()
		if ctx.Err() != nil {
			set(Stopped, nil)
			return
		}
		if paused {
			continue
		}
		if _, ok := errors.AsType[*incompatibleError](err); ok {
			set(Incompatible, err)
			return
		}
		set(Crashed, err)
		if !up.IsZero() && time.Since(up) >= s.timing.backoffReset {
			delay = s.timing.backoffMin
		}
		select {
		case <-ctx.Done():
			set(Stopped, nil)
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, s.timing.backoffMax)
	}
}

// logRing returns the plugin's recent log lines, which outlast its restarts.
func (s *Supervisor) logRing(id string) *logRing {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logs[id] == nil {
		s.logs[id] = &logRing{}
	}
	return s.logs[id]
}

// prepare builds the plugin's folder afresh from the store, and checks that
// its manifest is one this core can run.
func (s *Supervisor) prepare(id, version, dir string) (*manifest.Manifest, error) {
	if err := os.MkdirAll(s.runDir(), 0o700); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := s.store.Materialise(id, version, dir); err != nil {
		return nil, err
	}
	m, err := manifest.Load(dir)
	if err != nil {
		return nil, err
	}
	if reasons := s.Incompatibilities(m); len(reasons) > 0 {
		return nil, errors.New(strings.Join(reasons, "; "))
	}
	return m, nil
}
