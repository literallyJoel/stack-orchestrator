package server

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// ServiceRepoStatus inspects the configured checkouts used by a service.
func (s *StackService) ServiceRepoStatus(id, service string) ([]workspace.RepoStatus, error) {
	r, err := s.d.running(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	repos, err := r.serviceRepos(ctx, service)
	if err != nil {
		return nil, err
	}
	return workspace.InspectAll(ctx, repos), nil
}

// ServiceUpdates previews local changes and upstream commits in configured service checkouts.
func (s *StackService) ServiceUpdates(id string) (map[string][]workspace.CheckoutPreview, error) {
	r, err := s.d.running(id)
	if err != nil {
		return nil, err
	}
	result := map[string][]workspace.CheckoutPreview{}
	if len(r.stack.ServiceRepos) == 0 {
		return result, nil
	}
	ctx, cancel := requestContext()
	defer cancel()
	lookup, err := r.serviceRepoLookup(ctx)
	if err != nil {
		return nil, err
	}
	byService := make(map[string][]workspace.Repo)
	index := make(map[workspace.Repo]int)
	var checkouts []workspace.Repo
	for service := range r.stack.ServiceRepos {
		repos, _ := lookup(service)
		byService[service] = repos
		for _, repo := range repos {
			if _, ok := index[repo]; !ok {
				index[repo] = len(checkouts)
				checkouts = append(checkouts, repo)
			}
		}
	}
	previews := make([]*workspace.CheckoutPreview, len(checkouts))
	workspace.ReadRepos(len(checkouts), func(i int) {
		previews[i] = workspace.PreviewCheckout(ctx, workspace.InspectCheckout(ctx, checkouts[i]))
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for service, repos := range byService {
		for _, repo := range repos {
			if preview := previews[index[repo]]; preview != nil {
				result[service] = append(result[service], *preview)
			}
		}
	}
	return result, nil
}

// FetchServiceRepos refreshes the remote refs for the service's configured repos.
func (s *StackService) FetchServiceRepos(id, service string) (jobs.Info, error) {
	return s.d.startRuntimeJob(func() (overlayJob, error) {
		r, err := s.d.running(id)
		if err != nil {
			return overlayJob{}, err
		}
		ctx, cancel := requestContext()
		defer cancel()
		repos, err := r.serviceRepos(ctx, service)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: "check for updates to " + service, run: s.d.Fetches.FetchAll(repos, false)}, nil
	})
}

// UpdateServiceRepos fast-forwards the reviewed checkouts used by a service.
func (s *StackService) UpdateServiceRepos(id, service string, reviewed []workspace.RepoStatus) (jobs.Info, error) {
	return s.updateService(id, service, reviewed, false)
}

// UpdateAndRestart fast-forwards the reviewed checkouts before restarting a service.
func (s *StackService) UpdateAndRestart(id, service string, reviewed []workspace.RepoStatus) (jobs.Info, error) {
	return s.updateService(id, service, reviewed, true)
}

func (s *StackService) updateService(id, service string, reviewed []workspace.RepoStatus, restart bool) (jobs.Info, error) {
	if len(reviewed) == 0 {
		return jobs.Info{}, errors.New("no repo updates selected")
	}
	title := "update "
	if restart {
		title = "update and restart "
	}
	return s.d.startOverlayJob(func() (overlayJob, error) {
		r, err := s.d.running(id)
		if err != nil {
			return overlayJob{}, err
		}
		return overlayJob{title: title + service, run: func(ctx context.Context, log func(string)) error {
			repos, err := r.serviceRepos(ctx, service)
			if err != nil {
				return err
			}
			if err := updateServiceRepos(ctx, log, repos, reviewed); err != nil || !restart {
				return err
			}
			log("Restarting " + service)
			return r.command(func(project compose.Project) jobs.Func {
				return compose.Restart(project, service)
			})(ctx, log)
		}}, nil
	})
}

func (r running) serviceRepos(ctx context.Context, service string) ([]workspace.Repo, error) {
	if len(r.stack.ServiceRepos[service]) == 0 {
		return []workspace.Repo{}, nil
	}
	lookup, err := r.serviceRepoLookup(ctx)
	if err != nil {
		return nil, err
	}
	return lookup(service)
}

func reposByName(root string) (map[string]workspace.Repo, error) {
	canonical, err := workspace.Discover(root)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]workspace.Repo, len(canonical))
	for _, repo := range canonical {
		byName[repo.Name] = repo
	}
	return byName, nil
}

func (r running) serviceRepoLookup(ctx context.Context) (func(string) ([]workspace.Repo, error), error) {
	byName, err := reposByName(r.root)
	if err != nil {
		return nil, err
	}
	var overlayServices []string
	if r.overlay != nil {
		overlayServices = overlay.RecordedServices(r.root, r.stack, *r.overlay)
	}
	verified := map[string]error{}
	return func(service string) ([]workspace.Repo, error) {
		repos := []workspace.Repo{}
		seen := map[string]bool{}
		var failures []error
		usesOverlay := slices.Contains(overlayServices, service)
		for _, name := range r.stack.ServiceRepos[service] {
			if seen[name] {
				continue
			}
			seen[name] = true
			repo, ok := byName[name]
			if !ok {
				failures = append(failures, fmt.Errorf("%s is not a repo in the workspace", name))
				continue
			}
			if usesOverlay && r.overlay.HasRepo(name) {
				path := overlay.WorktreePath(r.root, r.overlay.ID, name)
				if _, ok := verified[name]; !ok {
					verified[name] = workspace.RequireLinkedWorktree(ctx, repo.Path, path)
				}
				repo.Path = path
				if err := verified[name]; err != nil {
					failures = append(failures, fmt.Errorf("worktree for %s: %w", name, err))
					continue
				}
			}
			repos = append(repos, repo)
		}
		return repos, errors.Join(failures...)
	}, nil
}

func updateServiceRepos(ctx context.Context, log func(string), repos []workspace.Repo, reviewed []workspace.RepoStatus) error {
	seen := map[string]bool{}
	for _, review := range reviewed {
		if seen[review.Name] {
			return fmt.Errorf("duplicate repo update for %s", review.Name)
		}
		seen[review.Name] = true
		repo := workspace.Repo{Name: review.Name, Path: review.Path}
		if !slices.Contains(repos, repo) {
			return fmt.Errorf("the configured checkout for %s changed; review the update again", review.Name)
		}
		if err := checkServiceRepoUpdate(ctx, repo, review.Branch); err != nil {
			return err
		}
	}
	for _, review := range reviewed {
		if err := checkServiceRepoUpdate(ctx, workspace.Repo{Name: review.Name, Path: review.Path}, review.Branch); err != nil {
			return err
		}
		log("Updating " + review.Name + " (" + review.Branch + ")")
		if err := workspace.FastForward(review.Path, false)(ctx, log); err != nil {
			return fmt.Errorf("%s: %w", review.Name, err)
		}
	}
	return nil
}

func checkServiceRepoUpdate(ctx context.Context, repo workspace.Repo, branch string) error {
	status := workspace.InspectCheckout(ctx, repo)
	if reason := workspace.FastForwardBlocker(status, false); reason != "" {
		return fmt.Errorf("%s was not updated: %s", repo.Name, reason)
	}
	if status.Branch != branch {
		return fmt.Errorf("the branch for %s changed; review the update again", repo.Name)
	}
	return nil
}
