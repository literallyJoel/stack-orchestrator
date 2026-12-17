package server

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/attention"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// The dashboard's reads (docs/plugins/core-api.md, "Dashboard data"). None of
// them changes anything or runs docker: they answer from what the monitor has
// sampled, except Running, which reads the checkouts' git state and caches it.
// Every one is in readMethods and in webaccess.DashboardMethods, so none of
// their payloads may hold a secret: no environment, token, file content, job
// output or log.

// History includes the host even when no stack is active. Container samples
// cover only times when the selected stack was active.
func (s *StatsService) History(stackID string, windowSeconds int) (stats.Series, error) {
	_, _, stack, err := s.d.stackOrActive(stackID)
	if err != nil && !errors.Is(err, errNoActiveStack) {
		return stats.Series{}, err
	}
	window := time.Duration(max(windowSeconds, 0)) * time.Second
	return s.d.monitor.history.Series(stack.ID, window, stats.DefaultHistoryPoints, s.d.monitor.now()), nil
}

// Health returns how each container of the stack is doing: whether it runs, its
// health check, since when, how it last exited, whether the kernel killed it for
// memory, and its restarts. It is as of the last background sample, at most
// HistoryInterval old. For a stack other than the active one only the state and
// health docker ps shows are known.
func (s *StatsService) Health(stackID string) ([]stats.ContainerState, error) {
	root, set, stack, err := s.d.stackOrActive(stackID)
	if errors.Is(err, errNoActiveStack) {
		return []stats.ContainerState{}, nil
	}
	if err != nil {
		return nil, err
	}
	st := s.d.monitor.snapshot()
	if st.sample == scopeFor(root, set, stack.ID) && st.states != nil {
		return st.states, nil
	}
	return statesFromListed(ownContainers(st.listed, stack.ProjectName)), nil
}

// Attention returns the most severe issues first, with stable IDs for
// issues that persist across samples.
func (s *StatsService) Attention() []attention.Item {
	st := s.d.monitor.snapshot()
	in := attention.Input{
		Now: s.d.monitor.now(), DockerError: st.dockerError, States: st.states, Expected: st.expected,
		Host: st.host, HostOK: st.hostOK, Disk: st.disk, Jobs: s.d.Jobs.List(),
	}
	if st.endpoints != nil {
		in.Endpoints = st.endpoints.Statuses()
	}
	in.StackRunning = slices.ContainsFunc(st.states, func(c stats.ContainerState) bool { return c.State == "running" })
	return attention.Evaluate(in)
}

// DiskUsage returns nil until the first successful Docker measurement.
func (s *StatsService) DiskUsage() *stats.DiskUsage { return s.d.monitor.snapshot().disk }

// Endpoints is a stack's endpoints and how they are doing.
type Endpoints struct {
	StackID string `json:"stackId"`
	// Probing is whether they are being probed now: they are while the stack,
	// which has to be the active one, has a container running.
	Probing   bool               `json:"probing"`
	Endpoints []endpoints.Status `json:"endpoints"`
}

// Endpoints returns the HTTP endpoints of the active stack with how each has
// been doing: found in its services' published ports and Traefik host rules, or
// listed in the stack's `endpoints` setting. They are probed every 30 seconds
// while the stack runs. Another stack has none.
func (s *StatsService) Endpoints(stackID string) (Endpoints, error) {
	root, set, stack, err := s.d.stackOrActive(stackID)
	if err != nil {
		return Endpoints{}, err
	}
	out := Endpoints{StackID: stack.ID, Endpoints: []endpoints.Status{}}
	st := s.d.monitor.snapshot()
	if st.sample != scopeFor(root, set, stack.ID) || st.endpoints == nil {
		return out, nil
	}
	out.Endpoints = st.endpoints.Statuses()
	out.Probing = slices.ContainsFunc(st.states, func(c stats.ContainerState) bool { return c.State == "running" })
	return out, nil
}

// StacksOverview returns every stack of the workspace with how many of its
// services run and whether any container is unhealthy.
func (s *StatsService) StacksOverview() []StackOverview {
	root, set, err := s.d.settings()
	if err != nil {
		return []StackOverview{}
	}
	return s.d.monitor.snapshot().overview(root, set)
}

// Run says what the stack runs from.
type Run struct {
	// Kind is "main" for the repos' main checkouts, "overlay" or "temporary".
	Kind string `json:"kind"`
	// Overlay is the overlay's ID, which is also its name, or "" for main.
	Overlay string `json:"overlay"`
	// ReturnTo is, for a temporary overlay, the overlay the stack goes back to
	// when it ends, "" for the main checkouts.
	ReturnTo string `json:"returnTo"`
}

// RunningRepo is a repo a service's code comes from, and the checkout it runs.
type RunningRepo struct {
	Repo string `json:"repo"`
	// Overlay is the overlay whose worktree is run, or "" for the main checkout.
	Overlay string `json:"overlay"`
	// Branch is the branch checked out, or "" when HEAD is detached.
	Branch string `json:"branch"`
	// Commit is HEAD's short hash and Subject its first line.
	Commit  string `json:"commit"`
	Subject string `json:"subject"`
	// Ahead and Behind are the commits ahead of and behind the branch's
	// upstream, as of the last fetch; 0 when it has none.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	// Changed is how many files have local changes.
	Changed int    `json:"changed"`
	Error   string `json:"error,omitempty"`
}

// RunningService is a service of the stack and the repos it is built from.
type RunningService struct {
	Service string `json:"service"`
	// Image is the service's image, or "" when it is built without one named.
	Image string        `json:"image"`
	Repos []RunningRepo `json:"repos"`
}

// Running is what a stack runs.
type Running struct {
	StackID  string           `json:"stackId"`
	Time     time.Time        `json:"time"`
	Run      Run              `json:"run"`
	Services []RunningService `json:"services"`
}

// runningCacheTTL is how long Running keeps its answer: git is asked for each
// repo, which is too much for every poll of a dashboard.
const runningCacheTTL = 30 * time.Second

// runningCache holds the latest Running of each stack that exists, so that a
// reader who asks for one stack after another cannot make the server run git
// for each. It holds at most one entry per stack of the settings.
type runningCache struct {
	mu      sync.Mutex
	entries map[string]*runningEntry
}

func (c *runningCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

// runningEntry is one stack's. Its lock is held while git is asked, so readers
// of the same stack wait for that answer rather than asking again.
type runningEntry struct {
	mu     sync.Mutex
	scope  monitorScope
	at     time.Time
	filled bool
	val    Running
}

// entry returns the stack's entry, making it when there is none, and forgets
// those of stacks that no longer exist.
func (c *runningCache) entry(set config.Settings, id string) *runningEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*runningEntry{}
	}
	for known := range c.entries {
		if !slices.ContainsFunc(set.Stacks, func(st config.Stack) bool { return st.ID == known }) {
			delete(c.entries, known)
		}
	}
	e := c.entries[id]
	if e == nil {
		e = &runningEntry{}
		c.entries[id] = e
	}
	return e
}

// Running returns the run the stack is on and, for each service, the repos its
// code comes from, with the branch, the commit (short hash and subject), and
// how far it is ahead of and behind its upstream. It is only as new as the last
// fetch, and is kept up to 30 seconds. The deployed revision is not here: the core
// knows nothing of what a deploy plugin deployed, so a card gets it from the
// plugin, `deploy.Status`, whose `current.commits` is the commit of each repo.
func (s *StatsService) Running(ctx context.Context, stackID string) (Running, error) {
	root, set, stack, err := s.d.stackOrActive(stackID)
	if err != nil {
		return Running{}, err
	}
	r, err := stackRuntime(root, set, stack)
	if err != nil {
		return Running{}, err
	}
	scope := scopeFor(root, set, stack.ID)
	cache := s.d.runningCache.entry(set, stack.ID)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.filled && cache.scope == scope && s.d.monitor.now().Sub(cache.at) < runningCacheTTL {
		return cache.val, nil
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	out := s.running(ctx, r, scope)
	cache.scope, cache.at, cache.val, cache.filled = scope, s.d.monitor.now(), out, true
	return out, nil
}

func (s *StatsService) running(ctx context.Context, r running, scope monitorScope) Running {
	out := Running{StackID: r.stack.ID, Time: s.d.monitor.now(), Run: Run{Kind: "main"}, Services: []RunningService{}}
	if r.overlay != nil {
		out.Run = Run{Kind: "overlay", Overlay: r.overlay.ID}
		if t := r.overlay.Temporary; t != nil {
			out.Run.Kind, out.Run.ReturnTo = "temporary", t.ReturnTo
		}
	}
	names := r.stack.Repos()
	repos := make([]RunningRepo, len(names))
	workspace.ReadRepos(len(names), func(i int) {
		name := names[i]
		checkout := r.checkout(name)
		repos[i] = RunningRepo{Repo: name, Overlay: checkout.Overlay}
		fillRepo(ctx, &repos[i], checkout.Path)
	})
	byName := map[string]RunningRepo{}
	for _, repo := range repos {
		byName[repo.Repo] = repo
	}

	st := s.d.monitor.snapshot()
	image := map[string]string{}
	seen := map[string]bool{}
	for svc := range r.stack.ServiceRepos {
		seen[svc] = true
	}
	if st.sample == scope {
		for _, svc := range st.services {
			seen[svc.Name], image[svc.Name] = true, svc.Image
		}
		for _, c := range st.states {
			seen[c.Service] = true
		}
	}
	for _, svc := range slices.Sorted(maps.Keys(seen)) {
		rs := RunningService{Service: svc, Image: image[svc], Repos: []RunningRepo{}}
		for _, name := range r.stack.ServiceRepos[svc] {
			if repo, ok := byName[name]; ok {
				rs.Repos = append(rs.Repos, repo)
			}
		}
		out.Services = append(out.Services, rs)
	}
	return out
}

// maxSubject bounds a commit subject.
const maxSubject = 200

// fillRepo reads the checkout at path: its branch, ahead and behind, changes,
// and HEAD's short hash and subject.
func fillRepo(ctx context.Context, repo *RunningRepo, path string) {
	st := workspace.InspectCheckout(ctx, workspace.Repo{Name: repo.Repo, Path: path})
	if st.Error != "" {
		repo.Error = st.Error
		return
	}
	repo.Branch, repo.Ahead, repo.Behind, repo.Changed = st.Branch, st.Ahead, st.Behind, st.Changed
	out, err := workspace.Git(ctx, path, "log", "-1", "--format=%h%x1f%s")
	if err != nil {
		repo.Error = "no commits"
		return
	}
	hash, subject, _ := strings.Cut(strings.TrimSpace(out), "\x1f")
	repo.Commit, repo.Subject = hash, clipText(subject, maxSubject)
}

func clipText(s string, n int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n-1]) + "…"
}

// ActivityService serves the dashboard's timeline.
type ActivityService struct{ d *Deps }

// Recent returns up to limit of the newest items of the activity log, newest
// first: jobs started and finished with their status, deploys and rollbacks
// (the jobs the deploy plugin starts), container restarts, out-of-memory kills,
// exits and health changes, and overlay and stack switches. The log holds the
// last 500 and starts empty with the server. A limit of 0 is 50, and the most is
// 200. Each new item is also sent as the "activity.item" event. An item holds a
// one-line message, never a job's output or arguments.
func (s *ActivityService) Recent(limit int) []activity.Item { return s.d.activity.Recent(limit) }
