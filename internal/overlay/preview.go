package overlay

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/mapping"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Preview describes what activating an overlay would do. Nothing is changed.
type Preview struct {
	Repos []RepoPreview `json:"repos"`
	// Rebuilt lists the services mapped to the overlay's repos. They are rebuilt
	// and recreated.
	Rebuilt []string `json:"rebuilt"`
	// ComposePending distinguishes an unavailable comparison from an empty diff.
	ComposePending bool `json:"composePending,omitempty"`
	// Added lists services only the branch defines, with the repo each probably
	// runs from.
	Added []AddedService `json:"added"`
	// Changed lists services the branch defines differently from the canonical
	// stack. They are recreated.
	Changed []string `json:"changed"`
	// Removed lists services the canonical stack defines that the branch does
	// not. Their containers are stopped and removed on activation.
	Removed  []string `json:"removed"`
	Warnings []string `json:"warnings"`
	Blocked  bool     `json:"blocked,omitempty"`
}

type RepoPreview struct {
	Repo     string   `json:"repo"`
	Branch   string   `json:"branch"`
	Worktree string   `json:"worktree"`
	Exists   bool     `json:"exists"`
	Pre      []string `json:"pre"`
	Post     []string `json:"post"`
}

type AddedService struct {
	Name   string `json:"name"`
	Mapped bool   `json:"mapped"`
	// Suggested is the repo the service probably runs from, if one was found.
	Suggested []string `json:"suggested"`
}

// Describe works out what activating o over stack would do. Compose changes are
// only known once the overlay's worktrees exist, so until then only the mapping
// and the branches are checked.
func Describe(ctx context.Context, root string, stack config.Stack, o config.Overlay) (Preview, error) {
	p := Preview{Repos: []RepoPreview{}, Rebuilt: []string{}, Added: []AddedService{}, Changed: []string{}, Removed: []string{}, Warnings: []string{}}
	if err := o.ValidatePaths(); err != nil {
		return p, err
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return p, err
	}
	known := map[string]bool{}
	for _, r := range repos {
		known[r.Name] = true
	}

	available := config.Overlay{ID: o.ID}
	allReady := true
	missing := false
	for _, r := range o.Repos {
		wt := WorktreePath(root, o.ID, r.Repo)
		rp := RepoPreview{Repo: r.Repo, Branch: r.Branch, Worktree: wt, Pre: labels(r.Pre), Post: labels(r.Post)}
		repo := workspace.RepoPath(root, r.Repo)
		exists, err := linkedWorktreeExists(ctx, repo, wt)
		rp.Exists = exists
		p.Repos = append(p.Repos, rp)
		if !rp.Exists {
			allReady = false
			if err != nil {
				p.Blocked = true
				p.Warnings = append(p.Warnings, fmt.Sprintf("%s: %v", r.Repo, err))
			} else {
				missing = true
			}
		} else if checkoutBranch(ctx, wt) != r.Branch {
			allReady = false
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s is not on %s yet, so its Compose changes cannot be previewed before activation", r.Repo, r.Branch))
		}
		if !known[r.Repo] {
			p.Blocked = true
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s is not in the workspace, so it cannot be used", r.Repo))
			continue
		}
		if err := CheckWorktree(ctx, root, o.ID, r.Repo, r.Branch); err != nil {
			p.Blocked = true
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s: %v", r.Repo, err))
		}
		available.Repos = append(available.Repos, r)
	}

	mapped := MappedServices(stack, available)
	p.ComposePending = !allReady
	if allReady && len(stack.ComposeFiles) > 0 {
		pl, err := newPlan(ctx, root, stack, o)
		var configErr overlayConfigError
		if errors.As(err, &configErr) {
			p.ComposePending = true
			p.Warnings = append(p.Warnings, configErr.Error())
			return p, nil
		}
		if err != nil {
			return p, err
		}
		svcs, err := compose.ParseServices(pl.resolved)
		if err != nil {
			return p, err
		}
		locations := append(repos, RepoWorktrees(root, available)...)
		for _, svc := range svcs {
			name := svc.Name
			if pl.base[name] {
				continue
			}
			suggested := mapping.Candidate(svc, locations)
			isMapped := len(stack.ServiceRepos[name]) > 0
			p.Added = append(p.Added, AddedService{Name: name, Mapped: isMapped, Suggested: suggested})
			if !isMapped {
				hint := "its code will not come from the branch"
				if len(suggested) > 0 {
					hint += fmt.Sprintf("; map it to %s in the stack", suggested[0])
				}
				p.Warnings = append(p.Warnings, fmt.Sprintf("%s is only in the branch's compose file, and %s", name, hint))
			}
		}
		for _, name := range pl.changed {
			if pl.base[name] {
				p.Changed = append(p.Changed, name)
			}
		}
		for name := range pl.base {
			if !pl.defined[name] {
				p.Removed = append(p.Removed, name)
			}
		}
		mapped = keepDefined(mapped, pl.defined)
	} else if missing {
		p.Warnings = append(p.Warnings, "Compose changes can be previewed once activation creates the worktrees.")
	}

	p.Rebuilt = append(p.Rebuilt, mapped...)
	for svc, repos := range stack.ServiceRepos {
		for _, r := range repos {
			if !known[r] {
				p.Warnings = append(p.Warnings, fmt.Sprintf("service %s maps to %s, which is not in the workspace", svc, r))
			}
		}
	}
	sort.Strings(p.Removed)
	sort.Strings(p.Warnings)
	return p, nil
}

func labels(steps config.Steps) []string {
	out := []string{}
	for _, st := range steps {
		if st.Runnable() {
			out = append(out, st.Label())
		}
	}
	return out
}
