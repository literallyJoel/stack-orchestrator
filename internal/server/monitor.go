package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
)

// The monitor samples in the background, whether or not anything watches, so
// the dashboard has history the moment it opens. What it costs, each run of the
// server:
//
//   - every HistoryInterval: one `docker ps`, and while the active stack has
//     containers, one `docker inspect` and, if one runs, one `docker stats`; and
//     the host's CPU, memory and disk. No compose file is read, so no hook runs;
//   - while the stack has containers, and only when something changed: the
//     stack's services as Compose resolves them, for the services it defines and
//     the endpoints in their ports and Traefik labels. This runs the stack's
//     compose hook, so it is not done on a timer. The result is kept for the
//     stack, its active overlay and run, and its compose files and hook (their
//     sizes and times, checked every slowTick, which runs nothing), and read
//     again when that changes, when the server says config:changed, or when
//     containers appear for a stack whose last reading failed or was never made;
//   - every ProbeInterval, while a container runs: an HTTP GET to each endpoint;
//   - every DiskInterval: `docker system df`.
//
// Memory is bounded: the history keeps at most 720 + 1440 samples
// (stats.History), each endpoint 2880 probes and the activity log 500 items.
const (
	// HistoryInterval is how often the host and the active stack are sampled.
	HistoryInterval = 10 * time.Second
	// ProbeInterval is how often endpoints are probed.
	ProbeInterval = 30 * time.Second
	// DiskInterval is how often Docker's disk use is measured, which is slow.
	DiskInterval = 10 * time.Minute
	// slowTick is how often the slow loop checks whether something is due.
	slowTick = 15 * time.Second
	// samplingTimeout bounds one sample, so a stuck docker cannot pile them up.
	samplingTimeout = 30 * time.Second
	diskTimeout     = 2 * time.Minute
)

// Monitor holds what the background sampling has found, and answers the
// dashboard's reads from it: none of them runs docker.
type Monitor struct {
	d       *Deps
	docker  stats.Docker
	history *stats.History
	client  *endpointClient
	now     func() time.Time
	// hostUsage measures the host, and is replaced in tests.
	hostUsage func(ctx context.Context, path string) (stats.Host, error)
	// readServices reads a stack's services, running its compose hook, and is
	// replaced in tests.
	readServices func(ctx context.Context, r running) ([]compose.Service, error)

	// restartRuns is, for each container that restarts, the activity item that
	// counts its restarts; only noteChanges uses it.
	restartMu   sync.Mutex
	restartRuns map[string]*restartRun

	mu    sync.RWMutex
	state monitorState

	startOnce sync.Once
	stop      context.CancelFunc
	done      sync.WaitGroup
}

// endpointClient is what probing uses, replaceable in tests.
type endpointClient struct {
	probe func(ctx context.Context, ep endpoints.Endpoint) endpoints.Result
}

// Stack IDs are local to a workspace. Reapplying the same overlay can also
// select a different set of worktrees.
type monitorScope struct {
	root, stackID, overlay, generation string
	active                             bool
}

func scopeFor(root string, set config.Settings, id string) monitorScope {
	scope := monitorScope{root: root, stackID: id, active: id == set.ActiveStackID}
	if scope.active {
		scope.overlay = set.ActiveOverlayID
		if run := set.ActiveOverlayRun; run != nil {
			scope.generation = run.Generation
		}
	}
	return scope
}

func (scope monitorScope) sameStack(other monitorScope) bool {
	return scope.root == other.root && scope.stackID == other.stackID
}

type monitorState struct {
	sampled     bool
	sample      monitorScope
	dockerError string
	host        stats.Host
	hostOK      bool
	states      []stats.ContainerState
	listed      []stats.Listed
	// expected and services are the active stack's, as last read.
	expected  []string
	services  []compose.Service
	endpoints *endpoints.Tracker
	// servicesPrint fingerprints the inputs. Do not retry a failed compose
	// hook until something changes or the containers return.
	servicesKey    monitorScope
	servicesPrint  string
	servicesFailed bool
	servicesDirty  bool
	disk           *stats.DiskUsage
	diskAt         time.Time

	// previous is what the last sample saw, to tell what changed.
	previous       map[string]stats.ContainerState
	previousDocker bool
}

func newMonitor(d *Deps) *Monitor {
	m := &Monitor{
		d:         d,
		docker:    stats.DockerCLI,
		history:   stats.NewHistory(HistoryInterval),
		now:       time.Now,
		hostUsage: stats.HostUsage,
		readServices: func(ctx context.Context, r running) ([]compose.Service, error) {
			project, err := r.prepare(ctx)
			if err != nil {
				return nil, err
			}
			return compose.Services(ctx, project)
		},
		restartRuns: map[string]*restartRun{},
	}
	client := endpoints.NewClient()
	m.client = &endpointClient{probe: func(ctx context.Context, ep endpoints.Endpoint) endpoints.Result {
		return endpoints.Probe(ctx, client, ep, m.now)
	}}
	return m
}

// Start begins sampling, and does nothing when it has begun.
func (m *Monitor) Start() {
	m.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		m.stop = cancel
		m.every(ctx, HistoryInterval, samplingTimeout, m.sample)
		m.every(ctx, slowTick, diskTimeout, m.slow)
		m.every(ctx, ProbeInterval, samplingTimeout, m.probe)
	})
}

// Stop ends the sampling and waits for what runs to return.
func (m *Monitor) Stop() {
	if m.stop != nil {
		m.stop()
	}
	m.done.Wait()
}

// every runs fn at once, then each interval, until ctx ends, giving each run
// timeout. A run that takes longer than the interval delays the next.
func (m *Monitor) every(ctx context.Context, interval, timeout time.Duration, fn func(context.Context)) {
	m.done.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			run, cancel := context.WithTimeout(ctx, timeout)
			fn(run)
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

// sample takes one sample of the host and the active stack.
func (m *Monitor) sample(ctx context.Context) {
	now := m.now()
	root, set, settingsErr := m.d.settings()
	hostPath := root
	if hostPath == "" {
		hostPath, _ = os.UserHomeDir()
	}
	host, hostErr := m.hostUsage(ctx, hostPath)
	tick := stats.Tick{Time: now, Host: host, HostOK: hostErr == nil}

	listed, dockerErr := stats.List(ctx, m.docker)
	var stack config.Stack
	haveStack := false
	if settingsErr == nil {
		var err error
		stack, err = set.FindStack(set.ActiveStackID)
		haveStack = err == nil
	}

	var states []stats.ContainerState
	var usage []stats.Container
	if dockerErr == nil && haveStack {
		own := ownContainers(listed, stack.ProjectName)
		var err error
		if usage, states, err = stats.Measure(ctx, m.docker, own); err != nil {
			// Inspect failed, perhaps for a container removed since the listing:
			// what docker ps said is still true.
			usage, states = []stats.Container{}, statesFromListed(own)
		}
	}
	if haveStack {
		tick.StackID, tick.Containers = stack.ID, usage
	}
	m.history.Add(tick)

	scope := scopeFor(root, set, tick.StackID)
	dockerOK := dockerErr == nil
	m.mu.Lock()
	prev := m.state
	m.state.sampled, m.state.sample = true, scope
	m.state.host, m.state.hostOK = host, hostErr == nil
	m.state.listed, m.state.states = listed, states
	m.state.dockerError = ""
	if dockerErr != nil {
		m.state.dockerError = dockerErr.Error()
		m.state.states = nil
	}
	m.state.previous = map[string]stats.ContainerState{}
	for _, s := range states {
		m.state.previous[s.Container] = s
	}
	m.state.previousDocker = dockerOK
	m.mu.Unlock()

	m.noteChanges(now, prev, scope, stack.Name, dockerOK, states)
}

func ownContainers(listed []stats.Listed, project string) []stats.Listed {
	own := []stats.Listed{}
	for _, c := range listed {
		if c.Project == project {
			own = append(own, c)
		}
	}
	return own
}

// statesFromListed is a container's state as docker ps tells it, without the
// detail docker inspect gives.
func statesFromListed(listed []stats.Listed) []stats.ContainerState {
	states := make([]stats.ContainerState, 0, len(listed))
	for _, c := range listed {
		states = append(states, stats.ContainerState{Service: c.Service, Container: c.Container, State: c.State, Health: c.Health})
	}
	return states
}

// noteChanges adds to the activity log what changed since the last sample.
// Nothing is noted for the first sample, or for a stack that was not the one
// sampled before: there is nothing to compare with.
func (m *Monitor) noteChanges(now time.Time, prev monitorState, scope monitorScope, stackName string, dockerOK bool, states []stats.ContainerState) {
	log := m.d.activity
	if log == nil || !prev.sampled {
		return
	}
	switch {
	case prev.previousDocker && !dockerOK:
		log.Add(activity.Item{Time: now, Kind: activity.DockerUnreachable, Severity: activity.Error, Message: "Docker can't be reached"})
	case !prev.previousDocker && dockerOK:
		log.Add(activity.Item{Time: now, Kind: activity.DockerReachedAgain, Severity: activity.Success, Message: "Docker can be reached again"})
	}
	stackID := scope.stackID
	if !prev.sample.sameStack(scope) {
		m.forgetRestartRuns(nil)
		if stackID != "" {
			log.Add(activity.Item{Time: now, Kind: activity.StackSwitched, Message: "Switched to stack " + stackName, Stack: stackID})
		}
		return
	}
	for _, cur := range states {
		old, known := prev.previous[cur.Container]
		if !known {
			continue
		}
		name := cur.Service
		if name == "" {
			name = cur.Container
		}
		note := func(kind, severity, message string) {
			log.Add(activity.Item{Time: now, Kind: kind, Severity: severity, Message: message, Stack: stackID, Service: cur.Service})
		}
		if cur.OOMKilled && (!old.OOMKilled || changed(old.StartedAt, cur.StartedAt)) {
			note(activity.ContainerOOM, activity.Error, name+" was killed for running out of memory")
		}
		if cur.Restarts < old.Restarts {
			// Docker counts from 0 again for a container made again.
			m.forgetRestartRuns(func(c string) bool { return c != cur.Container })
		}
		if cur.Restarts > old.Restarts {
			m.noteRestart(now, stackID, cur, name, cur.Restarts-old.Restarts)
		}
		if old.State == "running" && cur.State != "running" && cur.State != "restarting" && cur.State != "paused" {
			if cur.ExitCode == 0 {
				note(activity.ContainerExited, activity.Info, name+" stopped")
			} else {
				note(activity.ContainerExited, activity.Error, fmt.Sprintf("%s exited with code %d", name, cur.ExitCode))
			}
		}
		switch {
		case old.Health != stats.HealthUnhealthy && cur.Health == stats.HealthUnhealthy:
			note(activity.ContainerUnhealthy, activity.Error, name+" became unhealthy")
		case old.Health == stats.HealthUnhealthy && cur.Health == stats.HealthHealthy:
			note(activity.ContainerHealthy, activity.Success, name+" is healthy again")
		}
	}
	// A container that is gone starts a new count when it is back.
	if dockerOK {
		m.forgetRestartRuns(func(c string) bool {
			return slices.ContainsFunc(states, func(s stats.ContainerState) bool { return s.Container == c })
		})
	}
}

// RestartQuiet is how long a container must go without restarting for its next
// restart to be a new item in the activity log rather than one more in the item
// that counts them.
const RestartQuiet = 10 * time.Minute

// restartRun is the activity item that counts one container's restarts.
type restartRun struct {
	item  uint64
	first time.Time
	last  time.Time
	count int
}

// noteRestart records that a container restarted n times since the last sample.
// Restarts of one container that follow each other within RestartQuiet are one
// item that is updated, so a container in a restart loop is one line in the log
// rather than the whole log.
func (m *Monitor) noteRestart(now time.Time, stackID string, c stats.ContainerState, name string, n int) {
	log := m.d.activity
	m.restartMu.Lock()
	defer m.restartMu.Unlock()
	if run := m.restartRuns[c.Container]; run != nil && now.Sub(run.last) < RestartQuiet {
		count, first := run.count+n, run.first
		if _, ok := log.Update(run.item, func(it *activity.Item) {
			it.Time, it.Count, it.Since, it.Message = now, count, first, restartMessage(name, count)
		}); ok {
			run.last, run.count = now, count
			return
		}
	}
	item := log.Add(activity.Item{
		Time: now, Kind: activity.ContainerRestarted, Severity: activity.Warning, Message: restartMessage(name, n),
		Stack: stackID, Service: c.Service, Count: n, Since: now,
	})
	m.restartRuns[c.Container] = &restartRun{item: item.ID, first: now, last: now, count: n}
}

func restartMessage(name string, count int) string {
	if count == 1 {
		return name + " restarted"
	}
	return fmt.Sprintf("%s restarted %d times", name, count)
}

// forgetRestartRuns drops the counts of the containers keep says not to keep;
// with nil, all of them.
func (m *Monitor) forgetRestartRuns(keep func(container string) bool) {
	m.restartMu.Lock()
	defer m.restartMu.Unlock()
	for c := range m.restartRuns {
		if keep == nil || !keep(c) {
			delete(m.restartRuns, c)
		}
	}
}

func changed(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a != b
	}
	return !a.Equal(*b)
}

// StackOverview is one stack of the workspace and how it is running.
type StackOverview struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	// Containers is how many it has, whatever their state.
	Containers int `json:"containers"`
	// Running is how many services have a container running, and Total how many
	// services it has: for the active stack those it defines, for another those
	// that have a container.
	Running int `json:"running"`
	Total   int `json:"total"`
	// Unhealthy is how many containers are unhealthy, restarting or dead.
	Unhealthy int `json:"unhealthy"`
}

func unhealthy(state, health string) bool {
	return health == stats.HealthUnhealthy || state == "restarting" || state == "dead"
}

func (state monitorState) overview(root string, set config.Settings) []StackOverview {
	activeSample := state.sample == scopeFor(root, set, set.ActiveStackID)
	out := make([]StackOverview, 0, len(set.Stacks))
	for _, st := range set.Stacks {
		o := StackOverview{ID: st.ID, Name: st.Name, Active: st.ID == set.ActiveStackID}
		running, all := map[string]bool{}, map[string]bool{}
		for _, c := range ownContainers(state.listed, st.ProjectName) {
			o.Containers++
			all[c.Service] = true
			if c.State == "running" {
				running[c.Service] = true
			}
			if unhealthy(c.State, c.Health) {
				o.Unhealthy++
			}
		}
		// The active stack's detail is more exact than docker ps' text.
		if o.Active && activeSample && len(state.states) > 0 {
			o.Unhealthy = 0
			for _, c := range state.states {
				if unhealthy(c.State, c.Health) {
					o.Unhealthy++
				}
			}
		}
		if o.Active && activeSample {
			for _, svc := range state.expected {
				all[svc] = true
			}
		}
		o.Running, o.Total = len(running), len(all)
		out = append(out, o)
	}
	return out
}

// slow does what is due at a slower pace than sampling: reading the stack's
// services, and Docker's disk use.
func (m *Monitor) slow(ctx context.Context) {
	m.refreshServices(ctx)
	m.mu.RLock()
	due := m.now().Sub(m.state.diskAt) >= DiskInterval
	m.mu.RUnlock()
	if due {
		m.measureDisk(ctx)
	}
}

// measureDisk runs docker system df, keeping the last measurement when it
// fails.
func (m *Monitor) measureDisk(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, diskTimeout)
	defer cancel()
	disk, err := stats.DockerDiskUsage(ctx, m.docker, m.now())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.diskAt = m.now()
	// A periodic sample can finish after a newer post-prune measurement.
	if err == nil && (m.state.disk == nil || !disk.Time.Before(m.state.disk.Time)) {
		m.state.disk = &disk
	}
}

// invalidate makes the next refreshServices read the services again, as when
// the settings changed.
func (m *Monitor) invalidate() {
	m.mu.Lock()
	m.state.servicesDirty = true
	m.mu.Unlock()
}

// discoveryPrint is what the active stack's services are read from: the stack's
// compose files (with their sizes and times, so an edit counts), project, profiles
// and hook, and the overlay and run active for it. It reads no file's content
// and runs nothing. The stack's endpoints are not part of it: they do not change
// the services.
func discoveryPrint(r running) (string, error) {
	stack := r.stack
	type file struct {
		Path string
		Size int64
		Time int64
	}
	input := struct {
		ID, Project, Hook string
		Files             []file
		Profiles          []string
		Overlay           *config.Overlay
	}{Overlay: r.overlay, ID: stack.ID, Project: stack.ProjectName, Hook: stack.ComposeHook, Profiles: stack.Profiles}
	for _, path := range stack.ComposeFiles {
		f := file{Path: path}
		if !filepath.IsAbs(path) {
			path = filepath.Join(r.root, path)
		}
		if info, err := os.Stat(path); err == nil {
			f.Size, f.Time = info.Size(), info.ModTime().UnixNano()
		}
		input.Files = append(input.Files, f)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// refreshServices reads the active stack's services and the endpoints in them,
// when the stack has containers and what they are read from has changed (see
// discoveryPrint), config:changed has been said, or the stack's last reading
// failed and its containers are back. Otherwise it reads nothing: the compose
// hook, which this runs, is not run on a timer.
func (m *Monitor) refreshServices(ctx context.Context) {
	m.mu.RLock()
	sample, containers := m.state.sample, len(m.state.states)
	oldKey, oldPrint, failed, dirty := m.state.servicesKey, m.state.servicesPrint, m.state.servicesFailed, m.state.servicesDirty
	m.mu.RUnlock()
	if sample.stackID == "" {
		return
	}
	if containers == 0 {
		// A reading that failed is tried again when the containers come back.
		if failed {
			m.mu.Lock()
			m.state.servicesPrint = ""
			m.mu.Unlock()
		}
		return
	}
	root, set, stack, err := m.d.stackOrActive("")
	if err != nil {
		return
	}
	key := scopeFor(root, set, stack.ID)
	if key != sample {
		return
	}
	r, err := stackRuntime(root, set, stack)
	if err != nil {
		return
	}
	fp, err := discoveryPrint(r)
	if err != nil {
		return
	}
	if !dirty && fp == oldPrint && key == oldKey {
		return
	}
	// A config:changed that comes while this runs is not lost.
	m.mu.Lock()
	m.state.servicesDirty = false
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	services, err := m.readServices(ctx, r)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.sample != key {
		m.state.servicesDirty = true
		return
	}
	m.state.servicesKey, m.state.servicesPrint, m.state.servicesFailed = key, fp, err != nil
	if err == nil || key != oldKey {
		if err != nil {
			services = nil
		}
		m.state.services = services
		m.state.expected = nil
		for _, svc := range services {
			m.state.expected = append(m.state.expected, svc.Name)
		}
	}
	// A probe can finish after a switch. Keep the original tracker
	// for that probe. An overlay refresh keeps this stack's uptime.
	if !key.sameStack(oldKey) {
		m.state.endpoints = new(endpoints.Tracker)
	}
	configured := make([]endpoints.Configured, 0, len(stack.Endpoints))
	for _, e := range stack.Endpoints {
		configured = append(configured, endpoints.Configured{Name: e.Name, URL: e.URL, ExpectedStatus: e.ExpectedStatus})
	}
	m.state.endpoints.Set(endpoints.Discover(m.state.services, configured, stack.EndpointsOnly))
}

// probe probes the active stack's endpoints, all at once, while a container of
// the stack runs.
func (m *Monitor) probe(ctx context.Context) {
	m.mu.RLock()
	running := slices.ContainsFunc(m.state.states, func(s stats.ContainerState) bool { return s.State == "running" })
	tracker := m.state.endpoints
	running = running && m.state.servicesKey == m.state.sample
	m.mu.RUnlock()
	if !running || tracker == nil {
		return
	}
	var wg sync.WaitGroup
	for _, ep := range tracker.Endpoints() {
		wg.Go(func() {
			tracker.Record(ep.ID, m.client.probe(ctx, ep))
		})
	}
	wg.Wait()
}

// snapshot returns the state with its lists copied.
func (m *Monitor) snapshot() monitorState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.state
	s.states = slices.Clone(s.states)
	if s.servicesKey != s.sample {
		s.expected, s.services, s.endpoints = nil, nil, nil
	} else {
		s.expected = slices.Clone(s.expected)
		s.services = slices.Clone(s.services)
	}
	return s
}
