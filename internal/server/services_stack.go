package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/strategy"
)

type StackService struct{ d *Deps }

// Status lists the stack's containers. Those the active overlay recreated are
// tagged with it, so they stand out.
func (s *StackService) Status(id string) ([]compose.Container, error) {
	r, err := s.d.running(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return r.status(ctx)
}

func (r running) status(ctx context.Context) ([]compose.Container, error) {
	project, err := r.prepare(ctx)
	if err != nil {
		return nil, err
	}
	containers, err := compose.Status(ctx, project)
	if err != nil || r.overlay == nil {
		return containers, err
	}
	recreated := map[string]bool{}
	for _, name := range overlay.RecordedServices(r.root, r.stack, *r.overlay) {
		recreated[name] = true
	}
	for i := range containers {
		if recreated[containers[i].Service] {
			containers[i].Overlay = r.overlay.ID
		}
	}
	return containers, nil
}

type ServiceView struct {
	Name  string   `json:"name"`
	Image string   `json:"image"`
	Repos []string `json:"repos"`
}

func (s *StackService) Services(id string) ([]ServiceView, error) {
	r, err := s.d.running(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return r.services(ctx)
}

func (r running) services(ctx context.Context) ([]ServiceView, error) {
	project, err := r.prepare(ctx)
	if err != nil {
		return nil, err
	}
	svcs, err := compose.Services(ctx, project)
	if err != nil {
		return nil, err
	}
	out := make([]ServiceView, 0, len(svcs))
	for _, sv := range svcs {
		repos := r.stack.ServiceRepos[sv.Name]
		if repos == nil {
			repos = []string{}
		}
		out = append(out, ServiceView{Name: sv.Name, Image: sv.Image, Repos: repos})
	}
	return out, nil
}

func (s *StackService) updateStack(id string, update func(*config.Stack)) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	return s.d.updateSettings(root, func(set *config.Settings) error {
		stack, err := set.FindStack(id)
		if err != nil {
			return err
		}
		update(&stack)
		set.PutStack(stack)
		return nil
	})
}

// SetProfiles replaces the profiles enabled for a stack. A running stack is
// not changed until it is next started.
func (s *StackService) SetProfiles(id string, profiles []string) error {
	if profiles == nil {
		profiles = []string{}
	}
	return s.d.overlays.change(func() error {
		return s.updateStack(id, func(stack *config.Stack) { stack.Profiles = profiles })
	})
}

func (s *StackService) SetServiceTags(id, service string, tags []string) (map[string][]string, error) {
	return s.updateServiceTags(id, service, func([]string) []string { return tags })
}

func (s *StackService) EditServiceTags(id, service string, edit config.TagEdit) (map[string][]string, error) {
	return s.updateServiceTags(id, service, edit.Apply)
}

func (s *StackService) updateServiceTags(id, service string, update func([]string) []string) (map[string][]string, error) {
	if strings.TrimSpace(service) == "" {
		return nil, errors.New("service name is required")
	}
	var updated map[string][]string
	err := s.updateStack(id, func(stack *config.Stack) {
		updated = stack.UpdateServiceTags(service, update)
	})
	return updated, err
}

type stackAction struct {
	name, success string
	operation     func(compose.Project) jobs.Func
	// before and after are the gate points around the operation, if it has
	// any.
	before, after string
	// swaps says the operation recreates the stack's services, so those with
	// a swap strategy are swapped by it first.
	swaps bool
	swap  func(context.Context, compose.Project, []string, func(string)) error
	// recreate says a service whose strategy cannot run is recreated without
	// asking.
	recreate bool
}

var (
	stackUp    = stackAction{name: "up", success: "Stack started", operation: compose.Up, before: gates.StackBeforeUp, after: gates.StackAfterUp, swaps: true}
	stackDown  = stackAction{name: "down", success: "Stack stopped", operation: compose.Down}
	stackBuild = stackAction{name: "build", success: "Stack built", operation: compose.Build}
)

// Up starts the stack. It refuses, before changing anything, when a service's
// swap strategy cannot run and the stack does not fall back to recreate, so
// the user can choose UpWithRecreate.
func (s *StackService) Up(id string) (jobs.Info, error) {
	return s.start(id, stackUp)
}

// UpWithRecreate starts the stack as Up does, recreating each service whose
// swap strategy cannot run.
func (s *StackService) UpWithRecreate(id string) (jobs.Info, error) {
	up := stackUp
	up.recreate = true
	return s.start(id, up)
}

func (s *StackService) Down(id string) (jobs.Info, error) {
	return s.start(id, stackDown)
}

func (s *StackService) Build(id string) (jobs.Info, error) {
	return s.start(id, stackBuild)
}

func (s *StackService) Restart(id, service string) (jobs.Info, error) {
	return s.start(id, restartAction(service))
}

func restartAction(service string) stackAction {
	return stackAction{name: "restart " + service, operation: func(p compose.Project) jobs.Func { return compose.Restart(p, service) }}
}

func (s *StackService) Logs(ctx context.Context, id, service string) (jobs.Info, error) {
	r, err := s.d.running(id)
	if err != nil {
		return jobs.Info{}, err
	}
	// A viewer can read logs but cannot cancel a streaming job.
	follow := permissions(ctx).allows("JobService.Cancel")
	return s.d.Jobs.Start("logs "+service, r.command(func(p compose.Project) jobs.Func {
		return compose.Logs(p, service, follow)
	})), nil
}

func (s *StackService) start(id string, action stackAction) (jobs.Info, error) {
	return action.start(s.d, func() (running, error) { return s.d.running(id) })
}

func (a stackAction) start(d *Deps, resolve func() (running, error)) (jobs.Info, error) {
	return d.startRuntimeJob(func() (overlayJob, error) {
		r, err := resolve()
		if err != nil {
			return overlayJob{}, err
		}
		title := a.name
		if a.success != "" {
			title += " " + r.stack.Name
		}
		run, err := a.job(d, r)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title, a.success, run}, nil
	})
}

// runIn runs the action on the stack inside a job that someone else started,
// such as a plugin's, holding the runtime lock as start does.
func (a stackAction) runIn(ctx context.Context, d *Deps, id string, log func(string)) error {
	if !d.overlays.mu.TryRLock() {
		return errRuntimeBusy
	}
	defer d.overlays.mu.RUnlock()
	r, err := d.running(id)
	if err != nil {
		return err
	}
	run, err := a.job(d, r)
	if err != nil {
		return err
	}
	return run(ctx, log)
}

// job returns the action's operation on the stack, with its swap strategies
// and gates.
func (a stackAction) job(d *Deps, r running) (jobs.Func, error) {
	a, err := a.withStrategies(d, r.stack)
	if err != nil {
		return nil, err
	}
	return r.command(a.gated(r.stack, d.runGates)), nil
}

// withStrategies returns the action with each service of the stack that has a
// swap strategy swapped by it before the operation, when the action swaps. A
// strategy that cannot run is the user's to settle, unless the stack or the
// action falls back to recreate.
func (a stackAction) withStrategies(d *Deps, stack config.Stack) (stackAction, error) {
	if !a.swaps || len(stack.Strategies) == 0 || d.plugins == nil {
		return a, nil
	}
	unavailable, err := strategy.Unavailable(d.plugins, stack)
	if err != nil {
		return a, err
	}
	reasons := slices.Sorted(maps.Values(unavailable))
	if len(reasons) > 0 && !stack.StrategyFallback && !a.recreate {
		return a, fmt.Errorf("%s. Start the stack with recreate instead, or set it to fall back to recreate", strings.Join(reasons, "; "))
	}
	a.swap = func(ctx context.Context, p compose.Project, services []string, log func(string)) error {
		for _, reason := range reasons {
			log(reason + ", so it is recreated")
		}
		// Compose still lists containers from profiles that were switched off.
		// Never deploy or run a migration for a disabled service.
		picks := map[string]string{}
		for _, service := range services {
			if plugin := stack.Strategies[service]; plugin != "" && unavailable[service] == "" {
				picks[service] = plugin
			}
		}
		if len(picks) == 0 {
			return nil
		}
		return d.swaps.Run(ctx, d.plugins, p, stack, picks, d.runGates, log)
	}
	return a, nil
}

// gated returns the action's operation with the gates at its points around
// it, run for every service of the stack.
func (a stackAction) gated(stack config.Stack, gate gates.Func) func(compose.Project) jobs.Func {
	if a.before == "" {
		return a.operation
	}
	return func(p compose.Project) jobs.Func {
		return func(ctx context.Context, log func(string)) error {
			svcs, err := compose.Services(ctx, p)
			if err != nil {
				return err
			}
			services := make([]string, len(svcs))
			for i, sv := range svcs {
				services[i] = sv.Name
			}
			if err := gate(ctx, stack, a.before, services, log); err != nil {
				return err
			}
			if a.swap != nil {
				if err := a.swap(ctx, p, services, log); err != nil {
					return err
				}
			}
			if err := a.operation(p)(ctx, log); err != nil {
				return err
			}
			// Compose's --remove-orphans leaves services from disabled profiles.
			if err := compose.RemoveStrays(ctx, p, services, log); err != nil {
				return err
			}
			return gate(ctx, stack, a.after, services, log)
		}
	}
}

func (r running) command(fn func(compose.Project) jobs.Func) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		project, err := r.prepare(ctx)
		if err != nil {
			return err
		}
		return fn(project)(ctx, log)
	}
}
