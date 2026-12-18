package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/activity"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/slug"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// A temporary overlay is an ordinary overlay marked Temporary: made to look at
// a branch (or a few, with env and steps like any overlay), run from right
// away, and removed with its worktrees when it ends. Activation, gates and
// previews are unchanged. What differs is the run it remembers, ReturnTo,
// which every switch onto it records, and that moving off it tears it down.
// Its worktrees live under its own folder, which never existed before it
// started, so ending it cannot touch the main checkouts or another overlay.

const (
	maxTemporaryBranch = 48
	temporaryPrefix    = "temp-"
)

// StartTemporary creates a temporary overlay on the given repos and branches,
// with the env and steps a saved overlay can have, and runs the active stack
// from it, as a job. Each branch must already exist. name is optional: left
// empty, the overlay is named after its first branch. When the stack was
// running from an overlay, ending the temporary overlay returns to it.
func (s *OverlayService) StartTemporary(name string, repos []config.OverlayRepo, env map[string]string) (jobs.Info, error) {
	_, info, err := s.startTemporary(name, repos, env, identity.App)
	return info, err
}

// startTemporary is StartTemporary for caller, who is told to the plugins as
// the overlay's creator. It also returns the overlay's ID once the job is
// planned, for callers that hand it on, such as the agent tools.
func (s *OverlayService) startTemporary(name string, repos []config.OverlayRepo, env map[string]string, caller identity.Caller) (string, jobs.Info, error) {
	var id string
	info, err := s.d.startOverlayJob(func() (overlayJob, error) {
		root, set, err := s.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		stack, err := set.FindStack(set.ActiveStackID)
		if err != nil {
			return overlayJob{}, errors.New("choose a stack before starting a temporary overlay")
		}
		if _, err := set.ActiveOverlay(stack.ID); err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		if err := checkOverlayInput(ctx, root, repos, env); err != nil {
			return overlayJob{}, err
		}
		if err := checkTemporaryBranches(ctx, root, repos); err != nil {
			return overlayJob{}, err
		}
		if id, err = temporaryID(root, set, name, repos); err != nil {
			return overlayJob{}, err
		}
		repos, env := cloneRepos(repos), cloneEnv(env)
		return overlayJob{"temporary overlay " + id, "Temporary overlay ready", func(ctx context.Context, log func(string)) error {
			err := s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
				if exists {
					return fmt.Errorf("overlay %s already exists", id)
				}
				o.Repos, o.Env, o.Temporary = repos, env, &config.TemporaryOverlay{}
				return nil
			})
			s.d.overlayCreated(id, caller, err)
			if err != nil {
				return err
			}
			job, err := s.planSwitch(overlaySwitch{to: id})
			if err == nil {
				err = job.run(ctx, log)
			}
			if err != nil {
				return s.abandonTemporary(ctx, root, id, err, log)
			}
			return nil
		}}, nil
	})
	return id, info, err
}

func cloneRepos(repos []config.OverlayRepo) []config.OverlayRepo {
	out := slices.Clone(repos)
	for i := range out {
		out[i].Pre, out[i].Post = slices.Clone(out[i].Pre), slices.Clone(out[i].Post)
	}
	return out
}

func cloneEnv(env map[string]string) map[string]string {
	if len(env) == 0 {
		return nil
	}
	return maps.Clone(env)
}

// A temporary overlay never makes a branch, since there would be nothing to show.
func checkTemporaryBranches(ctx context.Context, root string, repos []config.OverlayRepo) error {
	for _, r := range repos {
		branches, err := workspace.Branches(ctx, workspace.RepoPath(root, r.Repo))
		if err != nil {
			return fmt.Errorf("%s: %w", r.Repo, err)
		}
		if !slices.ContainsFunc(branches, func(b workspace.Branch) bool { return b.Name == r.Branch }) {
			return fmt.Errorf("%s has no branch %s. Fetch it first, or pick an existing branch", r.Repo, r.Branch)
		}
	}
	return nil
}

// temporaryID is the overlay's ID: name when one was given, which must be free,
// and otherwise temp- and the first branch, with a number added when that is
// taken by an overlay or by a folder left on disk.
func temporaryID(root string, set config.Settings, name string, repos []config.OverlayRepo) (string, error) {
	if strings.TrimSpace(name) != "" {
		return freeName(root, set, name)
	}
	branch := slug.Slug(repos[0].Branch)
	if len(branch) > maxTemporaryBranch {
		branch = strings.Trim(branch[:maxTemporaryBranch], "-")
	}
	base := temporaryPrefix + branch
	if len(repos) > 1 {
		base += fmt.Sprintf("-and-%d-more", len(repos)-1)
	}
	return freeID(root, set, base)
}

// freeName is the overlay ID for name, which must be free.
func freeName(root string, set config.Settings, name string) (string, error) {
	id, err := overlay.ID(name)
	if err != nil {
		return "", err
	}
	_, exists := set.LookupOverlay(id)
	return id, checkFreeID(root, id, exists)
}

func checkFreeID(root, id string, exists bool) error {
	if taken, err := idTaken(root, id, exists); err != nil {
		return err
	} else if taken {
		return fmt.Errorf("an overlay or leftover folder called %s already exists. Pick another name", id)
	}
	return nil
}

// freeID is base, or base with a number added when that is taken by an overlay
// or by a folder left on disk.
func freeID(root string, set config.Settings, base string) (string, error) {
	for n := 1; ; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		_, exists := set.LookupOverlay(id)
		if taken, err := idTaken(root, id, exists); err != nil {
			return "", err
		} else if !taken {
			return overlay.ID(id)
		}
	}
}

func idTaken(root, id string, exists bool) (bool, error) {
	if exists {
		return true, nil
	}
	if _, err := os.Lstat(overlay.Dir(root, id)); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return false, nil
}

// recordReturn notes what the stack ran from before it moves onto a temporary
// overlay, so ending it goes back there. Moving from one temporary overlay to
// another keeps the first one's return, since the first ends. Other overlays
// are left alone.
func (s *OverlayService) recordReturn(root string, previous *config.Overlay, target config.Overlay) (config.Overlay, error) {
	if target.Temporary == nil || (previous != nil && previous.ID == target.ID) {
		return target, nil
	}
	back := ""
	if previous != nil {
		back = previous.ID
		if previous.Temporary != nil {
			back = previous.Temporary.ReturnTo
		}
	}
	if target.Temporary.ReturnTo == back {
		return target, nil
	}
	err := s.d.defineOverlay(root, target.ID, func(o *config.Overlay, exists bool) error {
		if !exists || o.Temporary == nil {
			return fmt.Errorf("overlay %s is not a temporary overlay", target.ID)
		}
		o.Temporary = &config.TemporaryOverlay{ReturnTo: back}
		// Activation verifies its input against the saved definition.
		target = *o
		return nil
	})
	return target, err
}

// abandonTemporary cleans up a temporary overlay that failed to start. One that
// never became active, with no changes in its worktrees, is removed. Anything
// else stays, marked temporary, and the error says where.
func (s *OverlayService) abandonTemporary(ctx context.Context, root, id string, cause error, log func(string)) error {
	set, err := config.LoadSettings(root)
	if err == nil && set.ActiveOverlayID != id {
		if o, ok := set.LookupOverlay(id); ok {
			err = s.retire(ctx, root, o, workspace.RemoveClean, nil, log)
		}
		if err == nil {
			return fmt.Errorf("temporary overlay did not start, and nothing was left behind: %w", cause)
		}
	}
	return fmt.Errorf("%w (the temporary overlay %s was kept; end it from the Overlays tab)", cause, id)
}

// retire removes a temporary overlay's worktrees, then its definition. The
// definition stays when any worktree could not be removed, so ending it can be
// retried.
func (s *OverlayService) retire(ctx context.Context, root string, o config.Overlay, mode workspace.RemovalMode, reviewIDs map[string]string, log func(string)) error {
	if err := overlay.Teardown(root, o.ID, repoNames(o), mode, reviewIDs)(ctx, log); err != nil {
		return err
	}
	return s.removeDefinition(root, o.ID)
}

func repoNames(o config.Overlay) []string {
	names := make([]string, 0, len(o.Repos))
	for _, r := range o.Repos {
		names = append(names, r.Repo)
	}
	return names
}

// removeDefinition deletes an overlay that is not active, and the record that
// would offer its folder back as an orphan once no worktrees are left in it.
func (s *OverlayService) removeDefinition(root, id string) error {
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
}

// retireAfterSwitch ends a temporary overlay the stack just moved off. It only
// removes worktrees without local changes. Otherwise the overlay stays,
// inactive, to be ended from the Overlays tab, where discarding or stashing is
// a choice.
func (s *OverlayService) retireAfterSwitch(ctx context.Context, root string, o config.Overlay, log func(string)) {
	log("== ending temporary overlay " + o.ID)
	if err := s.retire(ctx, root, o, workspace.RemoveClean, nil, log); err != nil {
		log(fmt.Sprintf("the temporary overlay %s was kept: %v. End it from the Overlays tab to stash or discard its changes", o.ID, err))
	} else {
		s.d.note(activity.Item{Kind: activity.TemporaryEnded, Overlay: o.ID, Message: "Ended temporary overlay " + o.ID})
	}
	s.d.emit(ConfigChangedEvent, true)
}

func (s *OverlayService) temporary(id string) (string, config.Settings, config.Overlay, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return "", set, config.Overlay{}, err
	}
	o, err := set.FindOverlay(id)
	if err != nil {
		return "", set, o, err
	}
	if o.Temporary == nil {
		return "", set, o, fmt.Errorf("overlay %s is not a temporary overlay", id)
	}
	return root, set, o, nil
}

// PreviewTemporaryEnd lists the temporary overlay's worktrees that are on disk,
// with any local changes that ending it would lose.
func (s *OverlayService) PreviewTemporaryEnd(id string) ([]workspace.Removal, error) {
	root, _, o, err := s.temporary(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	return overlay.PreviewTeardown(ctx, root, o.ID, repoNames(o))
}

// EndTemporary goes back to the run the temporary overlay came from, removes
// its worktrees as mode says, and deletes it, as a job. Local changes in the
// worktrees block the clean mode, so nothing changes until the caller chose
// to stash or discard them. When a worktree cannot be removed, the overlay
// stays, no longer running, so ending it can be retried.
func (s *OverlayService) EndTemporary(id string, mode workspace.RemovalMode, reviewIDs map[string]string) (jobs.Info, error) {
	return s.d.startOverlayJob(func() (overlayJob, error) {
		if err := mode.Validate(); err != nil {
			return overlayJob{}, err
		}
		root, set, o, err := s.temporary(id)
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		previews, err := overlay.PreviewTeardown(ctx, root, o.ID, repoNames(o))
		if err != nil {
			return overlayJob{}, err
		}
		for _, preview := range previews {
			if err := preview.Validate(mode, reviewIDs[preview.Path]); err != nil {
				return overlayJob{}, fmt.Errorf("%s: %w", preview.Repo, err)
			}
		}
		var back jobs.Func
		ended := "Ended temporary overlay " + o.ID
		stackID := ""
		if set.ActiveOverlayID == o.ID {
			stack, err := set.FindStack(set.ActiveStackID)
			if err != nil {
				return overlayJob{}, errors.New("choose a stack before ending a temporary overlay")
			}
			active, err := set.ActiveOverlay(stack.ID)
			if err != nil {
				return overlayJob{}, err
			}
			// The saved return overlay may have been deleted in the meantime.
			target, found := set.LookupOverlay(o.Temporary.ReturnTo)
			if !found || target.ID == o.ID || target.ID == "" {
				target = config.Overlay{}
			} else if err := target.ValidatePaths(); err != nil {
				return overlayJob{}, err
			}
			back = s.switchFunc(root, stack, active, target)
			stackID = stack.ID
			if target.ID == "" {
				ended += " and went back to the main checkouts"
			} else {
				ended += " and switched back to overlay " + target.ID
			}
		}
		return overlayJob{"end temporary overlay " + o.ID, "Temporary overlay ended", func(ctx context.Context, log func(string)) error {
			if back != nil {
				if err := back(ctx, log); err != nil {
					return fmt.Errorf("could not switch back, so the temporary overlay is still in place: %w", err)
				}
			}
			err := s.retire(ctx, root, o, mode, reviewIDs, log)
			s.d.emit(ConfigChangedEvent, true)
			if err != nil {
				return fmt.Errorf("the temporary overlay is no longer running, but it was not fully removed and stays in the Overlays tab: %w", err)
			}
			s.d.note(activity.Item{Kind: activity.TemporaryEnded, Overlay: o.ID, Stack: stackID, Message: ended})
			return nil
		}}, nil
	})
}

// KeepTemporary turns a temporary overlay into an ordinary overlay, so ending
// it or switching away no longer removes it.
func (s *OverlayService) KeepTemporary(id string) error {
	root, _, _, err := s.temporary(id)
	if err != nil {
		return err
	}
	return s.d.overlays.change(func() error {
		return s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
			if !exists || o.Temporary == nil {
				return fmt.Errorf("overlay %s is not a temporary overlay", id)
			}
			o.Temporary = nil
			return nil
		})
	})
}
