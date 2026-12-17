package overlay

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
)

// Activate runs the overlay in place of previous, which may be nil. It runs
// the gates at overlay.beforeActivate once it knows which services it will
// recreate, before it changes any, and at overlay.afterActivate once the
// overlay is active.
func Activate(root string, stack config.Stack, o config.Overlay, previous *config.Overlay, gate gates.Func) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if previous != nil {
			if err := previous.ValidatePaths(); err != nil {
				return err
			}
		}
		if len(stack.ComposeFiles) == 0 {
			return errors.New("the base stack has no compose files")
		}
		if err := Provision(root, o.ID, o.Repos)(ctx, log); err != nil {
			return err
		}
		if err := runScripts(ctx, root, o, pre, log); err != nil {
			return err
		}
		p, err := newPlan(ctx, root, stack, o)
		if err != nil {
			return err
		}
		data, err := Override(p.resolved, stack, root, o)
		if err != nil {
			return err
		}
		own := union(keepDefined(MappedServices(stack, o), p.defined), p.changed)
		services := own
		if previous != nil {
			services = union(services, keepDefined(RecordedServices(root, stack, *previous), p.defined))
		}
		if err := gate(ctx, stack, gates.OverlayBeforeActivate, services, log); err != nil {
			return err
		}
		target := p.project
		target.Env = append(target.Env, Env(root, o)...)
		if len(services) > 0 {
			target, err = compose.WithSecrets(ctx, target)
			if err != nil {
				return err
			}
		}
		published := o
		published.Activation = &config.OverlayActivation{Generation: rand.Text(), Services: own}
		path := overridePath(root, published)
		if err := store.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				if err := clearActivation(root, published); err != nil {
					log("could not remove unpublished override: " + err.Error())
				}
			}
		}()
		target.Files = append(target.Files, path)
		if err := recreate(ctx, target, services, log); err != nil {
			return err
		}
		if err := compose.RemoveStrays(ctx, target, slices.Sorted(maps.Keys(p.defined)), log); err != nil {
			return err
		}
		if err := checkRunning(ctx, target, services, log); err != nil {
			return err
		}
		if err := runScripts(ctx, root, o, post, log); err != nil {
			return err
		}
		if err := publishActivation(root, stack, previous, &published); err != nil {
			return err
		}
		committed = true
		cleanupPrevious(root, previous, log)
		return gate(ctx, stack, gates.OverlayAfterActivate, services, log)
	}
}

// Deactivate removes an overlay's override and recreates the services it used
// from the base configuration. Containers that only the overlay defined are
// removed. The worktrees are kept. It runs the gates at overlay.beforeActivate
// before it recreates the services, as activating the overlay that replaces
// this one would.
func Deactivate(root string, stack config.Stack, o config.Overlay, gate gates.Func) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		if err := o.ValidatePaths(); err != nil {
			return err
		}
		project, err := PrepareBase(ctx, root, stack)
		if err != nil {
			return err
		}
		base, err := compose.Resolved(ctx, project)
		if err != nil {
			return err
		}
		defs, err := serviceDefs(base)
		if err != nil {
			return err
		}
		defined := keySet(defs)
		services := keepDefined(RecordedServices(root, stack, o), defined)
		if err := gate(ctx, stack, gates.OverlayBeforeActivate, services, log); err != nil {
			return err
		}
		if len(services) > 0 {
			project, err = compose.WithSecrets(ctx, project)
			if err != nil {
				return err
			}
		}
		if err := recreate(ctx, project, services, log); err != nil {
			return err
		}
		if err := compose.RemoveStrays(ctx, project, slices.Sorted(maps.Keys(defined)), log); err != nil {
			return err
		}
		if err := publishActivation(root, stack, &o, nil); err != nil {
			return err
		}
		cleanupPrevious(root, &o, log)
		return nil
	}
}

func publishActivation(root string, stack config.Stack, previous, next *config.Overlay) error {
	return config.UpdateSettings(root, func(set *config.Settings) error {
		currentStack, err := set.FindStack(stack.ID)
		if err != nil {
			return err
		}
		// Tags, diagnostics, gate order and strategies can change
		// independently of the running project.
		currentStack.Checks, currentStack.ServiceTags, currentStack.GateOrder = stack.Checks, stack.ServiceTags, stack.GateOrder
		currentStack.Strategies, currentStack.StrategyFallback = stack.Strategies, stack.StrategyFallback
		current, err := set.ActiveOverlay(stack.ID)
		if err != nil {
			return err
		}
		// Plugins may annotate either overlay during a switch, for example
		// when Agents records who created a temporary overlay.
		if current != nil && previous != nil {
			current.Annotations = previous.Annotations
		}
		if set.ActiveStackID != stack.ID || !reflect.DeepEqual(currentStack, stack) || !reflect.DeepEqual(current, previous) {
			return errors.New("stack or overlay changed during the overlay switch")
		}
		if next != nil {
			definition, err := set.FindOverlay(next.ID)
			if err != nil {
				return err
			}
			definition.Activation = next.Activation
			definition.Annotations = next.Annotations
			if !reflect.DeepEqual(definition, *next) {
				return errors.New("overlay definition changed during activation")
			}
		}
		set.SetRunningOverlay(next, time.Now().Unix())
		return nil
	})
}

func cleanupPrevious(root string, previous *config.Overlay, log func(string)) {
	if previous != nil {
		if err := clearActivation(root, *previous); err != nil {
			log("could not remove the previous overlay's files: " + err.Error())
		}
	}
}

// recreate runs compose up for services with the stack's files, rebuilding
// their images. A service built by an overlay shares its image tag with the
// base, so recreating without a build would keep the other side's image.
func recreate(ctx context.Context, st compose.Project, services []string, log func(string)) error {
	if len(services) == 0 {
		log("no services to recreate")
		return nil
	}
	args := append([]string{"up", "-d", "--force-recreate", "--build"}, services...)
	log("== compose " + strings.Join(args, " "))
	return compose.Command(st, args...)(ctx, log)
}

type phase int

const (
	pre phase = iota
	post
)

func runScripts(ctx context.Context, root string, o config.Overlay, p phase, log func(string)) error {
	for _, r := range o.Repos {
		steps, name := stepsOf(r, p)
		dir := WorktreePath(root, o.ID, r.Repo)
		for _, st := range steps {
			if !st.Runnable() {
				continue
			}
			log(fmt.Sprintf("== %s %s %s: %s (in %s)", r.Repo, name, st.Label(), commandSummary(st.Run), dir))
			if err := jobs.Command(dir, Env(root, o), "sh", stepArgs(dir, st.Run)...)(ctx, log); err != nil {
				return fmt.Errorf("%s %s %q failed: %w", r.Repo, name, st.Label(), err)
			}
		}
	}
	return nil
}

// stepArgs runs a step that names a file in the repo as a script, and
// anything else as shell commands that stop at the first one that fails.
func stepArgs(dir, step string) []string {
	if info, err := os.Stat(filepath.Join(dir, step)); err == nil && info.Mode().IsRegular() {
		return []string{step}
	}
	return []string{"-e", "-c", step}
}

// commandSummary is the first line of a step's commands, for the job log.
func commandSummary(run string) string {
	first, rest, multi := strings.Cut(strings.TrimSpace(run), "\n")
	if !multi {
		return first
	}
	return fmt.Sprintf("%s … (+%d lines)", strings.TrimSpace(first), strings.Count(rest, "\n")+1)
}

func stepsOf(r config.OverlayRepo, p phase) (config.Steps, string) {
	if p == post {
		return r.Post, "post"
	}
	return r.Pre, "pre"
}

// checkRunning fails activation when a service it recreated is not running,
// such as one whose entrypoint exits on start. Compose reports success for
// those, so the last log lines of each are reported here. A container that
// exited with status 0 is treated as done, since some services are one-shot.
func checkRunning(ctx context.Context, st compose.Project, services []string, log func(string)) error {
	containers, err := compose.Status(ctx, st)
	if err != nil {
		return err
	}
	byService := map[string][]compose.Container{}
	for _, c := range containers {
		byService[c.Service] = append(byService[c.Service], c)
	}
	var failed []string
	for _, svc := range services {
		replicas := byService[svc]
		if len(replicas) == 0 {
			failed = append(failed, svc+" has no container")
			continue
		}
		for _, c := range replicas {
			if c.State == "running" || strings.HasPrefix(c.Status, "Exited (0)") {
				continue
			}
			msg := fmt.Sprintf("%s is %s (%s)", c.Name, c.State, c.Status)
			if tail, err := st.ContainerLogs(ctx, c.Name, 30); err == nil && tail != "" {
				log("== last log lines of " + c.Name + ":\n" + tail)
			}
			failed = append(failed, msg)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("services not running after activation: %s", strings.Join(failed, "; "))
	}
	return nil
}
