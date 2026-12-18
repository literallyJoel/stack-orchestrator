package server

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// OverlayService manages overlays: sets of repo branches laid over the base
// stack.
type OverlayService struct{ d *Deps }

type OverlayView struct {
	ID        string               `json:"id"`
	Active    bool                 `json:"active"`
	Repos     []config.OverlayRepo `json:"repos"`
	Env       map[string]string    `json:"env"`
	Worktrees []overlay.RepoStatus `json:"worktrees"`
	Services  []string             `json:"services"`
	// LastActive is when the overlay last ran, in Unix seconds, or 0 if never.
	LastActive int64 `json:"lastActive"`
}

func (s *OverlayService) List() ([]OverlayView, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return overlayViews(ctx, root, set)
}

func overlayViews(ctx context.Context, root string, set config.Settings) ([]OverlayView, error) {
	stack, _ := set.FindStack(set.ActiveStackID)
	out := make([]OverlayView, 0, len(set.Overlays))
	for _, o := range set.RecentOverlays() {
		if err := o.ValidatePaths(); err != nil {
			return nil, err
		}
		services := overlay.MappedServices(stack, o)
		if services == nil {
			services = []string{}
		}
		out = append(out, OverlayView{
			ID:         o.ID,
			Active:     set.ActiveOverlayID == o.ID,
			Repos:      o.Repos,
			Env:        o.Env,
			Worktrees:  overlay.Status(ctx, root, o),
			Services:   services,
			LastActive: set.OverlayLastActive[o.ID],
		})
	}
	return out, nil
}

// Save creates an overlay from name, or updates the overlay with id. Each repo
// needs a branch.
func (s *OverlayService) Save(id, name string, repos []config.OverlayRepo, env map[string]string) error {
	return s.save(id, name, repos, env, true)
}

func (s *OverlayService) save(id, name string, repos []config.OverlayRepo, env map[string]string, replace bool) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	for key := range env {
		if !sysenv.ValidName(key) {
			return fmt.Errorf("%q is not a valid environment variable name", key)
		}
	}
	if id == "" {
		if id, err = overlay.ID(name); err != nil {
			return err
		}
	}
	if len(repos) == 0 {
		return errors.New("choose at least one repo")
	}
	ctx, cancel := requestContext()
	defer cancel()
	for _, r := range repos {
		if _, err := workspace.Find(root, r.Repo); err != nil {
			return err
		}
		if err := workspace.ValidBranchName(ctx, r.Branch); err != nil {
			return fmt.Errorf("%s: %w", r.Repo, err)
		}
	}
	if len(env) == 0 {
		env = nil
	}
	return s.d.overlays.change(func() error {
		return s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
			if exists && !replace {
				return fmt.Errorf("overlay %s already exists. Pass update: true to change its repos, steps and env, or pick another id", id)
			}
			o.Repos, o.Env = repos, env
			return nil
		})
	})
}

// Delete removes an overlay's definition. Its worktrees are kept, with the
// record that lets them be adopted back. An overlay without worktrees leaves
// nothing behind.
func (s *OverlayService) Delete(id string) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	return s.d.overlays.change(func() error {
		if err := s.d.updateSettings(root, func(set *config.Settings) error {
			if set.ActiveOverlayID == id {
				return errors.New("deactivate the overlay before deleting it")
			}
			set.RemoveOverlay(id)
			return nil
		}); err != nil {
			return err
		}
		return overlay.Forget(root, id)
	})
}

// Orphans lists overlays whose worktrees are on disk but whose definition is
// missing from the settings, so they can be adopted back.
func (s *OverlayService) Orphans() ([]overlay.Orphan, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return overlay.Orphans(ctx, root, set)
}

// Adopt recreates an overlay definition from its worktrees on disk, or from
// the record saved beside them.
func (s *OverlayService) Adopt(id string) error {
	return s.d.overlays.change(func() error {
		root, set, err := s.d.settings()
		if err != nil {
			return err
		}
		ctx, cancel := requestContext()
		defer cancel()
		orphans, err := overlay.Orphans(ctx, root, set)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(orphans, func(o overlay.Orphan) bool { return o.ID == id })
		if i < 0 {
			return fmt.Errorf("no worktrees found for overlay %s", id)
		}
		if len(orphans[i].Repos) == 0 {
			return fmt.Errorf("overlay %s has no usable worktrees to adopt", id)
		}
		return s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
			if exists {
				return fmt.Errorf("overlay %s already exists", id)
			}
			o.Repos, o.Env = orphans[i].Repos, orphans[i].Env
			return nil
		})
	})
}

// Preview describes what activating an overlay would do over the active stack.
// It changes nothing.
func (s *OverlayService) Preview(id string) (overlay.Preview, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return overlay.Preview{}, err
	}
	o, err := set.FindOverlay(id)
	if err != nil {
		return overlay.Preview{}, err
	}
	stack, err := set.FindStack(set.ActiveStackID)
	if err != nil {
		return overlay.Preview{}, errors.New("choose a stack before previewing an overlay")
	}
	ctx, cancel := requestContext()
	defer cancel()
	return overlay.Describe(ctx, root, stack, o)
}

// Activate brings an overlay up over the active stack, as a job. The overlay
// that was active, if any, is replaced.
func (s *OverlayService) Activate(id string) (jobs.Info, error) {
	if id == "" {
		return jobs.Info{}, errors.New("an overlay ID is required")
	}
	return s.switchOverlay(overlaySwitch{to: id})
}

// Deactivate removes the active overlay, returning its services to the base
// stack, as a job. The overlay's worktrees are kept.
func (s *OverlayService) Deactivate() (jobs.Info, error) {
	return s.switchOverlay(overlaySwitch{})
}

// Use runs the active stack from an overlay, or from the main checkouts when id
// is "", as a job.
func (s *OverlayService) Use(id string) (jobs.Info, error) {
	return s.switchOverlay(overlaySwitch{to: id})
}

// Park moves the branches the listed repos' main checkouts are on, with their
// uncommitted changes, into a new overlay, as a job. Each main checkout
// switches to its default branch.
func (s *OverlayService) Park(name string, repos []string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		root, set, err := s.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		id, err := overlay.ID(name)
		if err != nil {
			return overlayJob{}, err
		}
		if _, exists := set.LookupOverlay(id); exists {
			return overlayJob{}, fmt.Errorf("overlay %s already exists; choose another name", id)
		}
		ctx, cancel := requestContext()
		defer cancel()
		parked, err := overlay.CheckPark(ctx, root, id, repos)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{"park in " + id, "Parked in an overlay", func(ctx context.Context, log func(string)) error {
			err := overlay.Park(root, id, parked)(ctx, log)
			s.d.emit(ConfigChangedEvent, true)
			return err
		}}, nil
	})
}

// BringIntoMain checks out an overlay's branches in their main checkouts, with
// the worktrees' uncommitted changes, then removes its worktrees and the
// overlay, as a job. A running overlay is replaced by the main checkouts,
// which are then on the same branches.
func (s *OverlayService) BringIntoMain(id string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		root, set, err := s.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		o, err := set.FindOverlay(id)
		if err != nil {
			return overlayJob{}, err
		}
		active, err := set.ActiveOverlay(set.ActiveStackID)
		if err != nil {
			return overlayJob{}, err
		}
		running := active != nil && active.ID == id
		var stack config.Stack
		if running {
			stack, err = set.FindStack(set.ActiveStackID)
			if err != nil {
				return overlayJob{}, err
			}
			o = *active
		}
		ctx, cancel := requestContext()
		defer cancel()
		if err := overlay.CheckBringIntoMain(ctx, root, o); err != nil {
			return overlayJob{}, err
		}
		return overlayJob{"bring " + id + " into main", "Overlay brought into the main checkouts", func(ctx context.Context, log func(string)) error {
			err := overlay.BringIntoMain(root, stack, o, running)(ctx, log)
			s.d.emit(ConfigChangedEvent, true)
			return err
		}}, nil
	})
}

// SetBranch switches one repo's worktree in an overlay to branch, as a job, and
// records the branch on the overlay.
func (s *OverlayService) SetBranch(id, repo, branch string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		root, set, err := s.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		o, err := set.FindOverlay(id)
		if err != nil {
			return overlayJob{}, err
		}
		if !o.HasRepo(repo) {
			return overlayJob{}, fmt.Errorf("%s is not part of overlay %s", repo, id)
		}
		ctx, cancel := requestContext()
		defer cancel()
		if err := workspace.ValidBranchName(ctx, branch); err != nil {
			return overlayJob{}, err
		}
		title := fmt.Sprintf("%s: switch %s to %s", id, repo, branch)
		return overlayJob{title: title, run: func(ctx context.Context, log func(string)) error {
			if err := overlay.SetBranch(root, id, repo, branch)(ctx, log); err != nil {
				return err
			}
			return s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
				if !exists {
					return fmt.Errorf("overlay %q not found", id)
				}
				for j := range o.Repos {
					if o.Repos[j].Repo == repo {
						o.Repos[j].Branch = branch
					}
				}
				return nil
			})
		}}, nil
	})
}

// Teardown removes the worktrees of the listed repos in an overlay, as a job.
// The active overlay cannot be torn down.
func (s *OverlayService) Teardown(id string, repos []string) (jobs.Info, error) {
	return s.TeardownWithMode(id, repos, workspace.RemoveClean, nil)
}

func (s *OverlayService) PreviewTeardown(id string, repos []string) ([]workspace.Removal, error) {
	root, err := s.teardownRoot(id, repos)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return overlay.PreviewTeardown(ctx, root, id, repos)
}

func (s *OverlayService) TeardownWithMode(id string, repos []string, mode workspace.RemovalMode, reviewIDs map[string]string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		if err := mode.Validate(); err != nil {
			return overlayJob{}, err
		}
		root, err := s.teardownRoot(id, repos)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{"remove worktrees for " + id, "Overlay worktrees removed", overlay.Teardown(root, id, repos, mode, reviewIDs)}, nil
	})
}

func (s *OverlayService) teardownRoot(id string, repos []string) (string, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return "", err
	}
	if set.ActiveOverlayID == id {
		return "", errors.New("deactivate the overlay before removing its worktrees")
	}
	o, err := set.FindOverlay(id)
	if err != nil {
		return "", err
	}
	for _, repo := range repos {
		if !o.HasRepo(repo) {
			return "", fmt.Errorf("%s is not part of overlay %s", repo, id)
		}
	}
	return root, nil
}

func (d *Deps) defineOverlay(root, id string, update func(*config.Overlay, bool) error) error {
	err := overlay.Define(root, id, update)
	var partial *overlay.RecoveryRecordError
	if err == nil || errors.As(err, &partial) {
		d.emit(ConfigChangedEvent, true)
	}
	return err
}
