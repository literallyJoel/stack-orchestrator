package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// pluginStacks are the stack operations plugins ask for through the core API
// (coreapi.Stacks). Each runs the path the app's own operation runs, inside
// the plugin's job.
type pluginStacks struct{ d *Deps }

// Deployments and rollbacks use the main checkouts' image tags. Writing
// them while an overlay is active would replace that overlay's images.
func (p pluginStacks) mainStack(id string) (running, error) {
	r, err := p.d.running(id)
	if err != nil {
		return running{}, err
	}
	if r.overlay != nil {
		return running{}, fmt.Errorf("the stack runs the overlay %s; deactivate it first", r.overlay.ID)
	}
	return r, nil
}

// Checkout fetches each repo the stack's services come from and checks out
// ref there, detached, so the stack next builds from it. It holds the overlay
// lock, as other changes to checkouts do, and refuses while an overlay is
// active, whose worktrees the stack runs instead.
func (p pluginStacks) Checkout(ctx context.Context, id, ref string, log func(string)) (map[string]string, error) {
	release, err := p.d.overlays.reserve()
	if err != nil {
		return nil, err
	}
	defer release()
	r, err := p.mainStack(id)
	if err != nil {
		return nil, err
	}
	names := r.stack.Repos()
	if len(names) == 0 {
		return nil, errors.New("the stack's services have no repos; set them in the stack's settings first")
	}
	// A release tag may have reached only some repos. Resolve it in all
	// of them before detaching any checkout.
	repos := make([]workspace.Repo, 0, len(names))
	commits := map[string]string{}
	for _, name := range names {
		repo, err := workspace.Find(r.root, name)
		if err != nil {
			return nil, err
		}
		log("== " + name)
		if workspace.HasOrigin(ctx, repo.Path) {
			if err := p.d.Fetches.FetchOrigin(repo.Path)(ctx, log); err != nil {
				return nil, err
			}
		}
		// Resolving first keeps a ref that looks like an option from reaching
		// checkout as one.
		commit, err := workspace.Git(ctx, repo.Path, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if err != nil {
			return nil, fmt.Errorf("%s has no commit %s: %w", name, ref, err)
		}
		commits[name] = strings.TrimSpace(commit)
		repos = append(repos, repo)
	}
	for _, repo := range repos {
		log("== checkout " + repo.Name)
		if err := workspace.GitJob(repo.Path, "checkout", "--detach", commits[repo.Name])(ctx, log); err != nil {
			return nil, err
		}
	}
	return commits, nil
}

func (p pluginStacks) Build(ctx context.Context, id string, log func(string)) error {
	return stackBuild.runIn(ctx, p.d, id, log)
}

func (p pluginStacks) Up(ctx context.Context, id string, log func(string)) error {
	return stackUp.runIn(ctx, p.d, id, log)
}

func (p pluginStacks) Images(ctx context.Context, id string) (map[string]string, error) {
	project, err := p.d.stackProject(ctx, id)
	if err != nil {
		return nil, err
	}
	return compose.Images(ctx, project)
}

func (p pluginStacks) TagImages(ctx context.Context, id string, images map[string]string, tag string, log func(string)) error {
	if !p.d.overlays.mu.TryRLock() {
		return errRuntimeBusy
	}
	defer p.d.overlays.mu.RUnlock()
	r, err := p.mainStack(id)
	if err != nil {
		return err
	}
	project, err := r.prepare(ctx)
	if err != nil {
		return err
	}
	return compose.TagImages(ctx, project, images, tag, log)
}
