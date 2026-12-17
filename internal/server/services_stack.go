package server

import (
	"context"
	"errors"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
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
	if strings.TrimSpace(service) == "" {
		return nil, errors.New("service name is required")
	}
	var updated map[string][]string
	err := s.updateStack(id, func(stack *config.Stack) {
		updated = stack.SetServiceTags(service, tags)
	})
	return updated, err
}

type stackAction struct {
	name, success string
	operation     func(compose.Project) jobs.Func
}

var (
	stackUp    = stackAction{"up", "Stack started", compose.Up}
	stackDown  = stackAction{"down", "Stack stopped", compose.Down}
	stackBuild = stackAction{"build", "Stack built", compose.Build}
)

func (s *StackService) Up(id string) (jobs.Info, error) {
	return s.start(id, stackUp)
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
	return stackAction{"restart " + service, "", func(p compose.Project) jobs.Func { return compose.Restart(p, service) }}
}

func (s *StackService) Logs(id, service string) (jobs.Info, error) {
	r, err := s.d.running(id)
	if err != nil {
		return jobs.Info{}, err
	}
	return s.d.Jobs.Start("logs "+service, r.command(func(p compose.Project) jobs.Func {
		return compose.Logs(p, service, true)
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
		return overlayJob{title, a.success, r.command(a.operation)}, nil
	})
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
