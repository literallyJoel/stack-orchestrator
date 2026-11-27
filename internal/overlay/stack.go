package overlay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/store"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

func BaseProject(st config.Stack) compose.Project {
	return compose.Project{Name: st.ProjectName, Files: st.ComposeFiles, Profiles: st.Profiles}
}

func PrepareBase(ctx context.Context, root string, st config.Stack) (compose.Project, error) {
	project := BaseProject(st)
	if st.ComposeHook != "" {
		project.Hook = &compose.Hook{Command: st.ComposeHook, Workspace: root}
	}
	return compose.Prepare(ctx, project)
}

// Compose resolves relative paths against its first file. If later files move
// into a worktree, the first must move too. The main checkout's .env still applies.
func PrepareOverlay(ctx context.Context, root string, stack config.Stack, o config.Overlay) (compose.Project, error) {
	// The overlay's variables are not part of the project. Comparing the
	// overlay's configuration with the canonical one must not see them, or every
	// service that reads them would look changed.
	if err := o.ValidatePaths(); err != nil {
		return compose.Project{}, err
	}
	out := BaseProject(stack)
	if stack.ComposeHook != "" {
		hook := &compose.Hook{
			Command: stack.ComposeHook, Workspace: root, Overlay: o.ID,
			Worktrees: map[string]string{}, Branches: map[string]string{},
		}
		for _, r := range o.Repos {
			hook.Worktrees[r.Repo] = WorktreePath(root, o.ID, r.Repo)
			hook.Branches[r.Repo] = r.Branch
		}
		out.Hook = hook
	}
	out.Files = make([]string, len(stack.ComposeFiles))
	worktrees := RepoWorktrees(root, o)
	for _, wt := range worktrees {
		if _, err := linkedWorktreeExists(ctx, workspace.RepoPath(root, wt.Name), wt.Path); err != nil {
			return compose.Project{}, fmt.Errorf("%s: %w", wt.Name, err)
		}
	}
	firstMoved := false
	for i, file := range stack.ComposeFiles {
		path, moved := swapped(root, file, worktrees)
		out.Files[i] = path
		if i == 0 && moved {
			firstMoved = true
			out.EnvFile = compose.EnvFile(BaseProject(stack))
		}
		if moved && !firstMoved {
			return compose.Project{}, fmt.Errorf("compose file %q is in an overlay repo, but the first compose file is not; put the file from the overlay's repo first", file)
		}
	}
	return compose.Prepare(ctx, out)
}

func swapped(root, file string, worktrees []workspace.Repo) (string, bool) {
	for _, r := range worktrees {
		if p, ok := relocate(file, workspace.RepoPath(root, r.Name), r.Path); ok {
			return p, true
		}
	}
	return file, false
}

// Running returns the stack as it runs while o is active: compose files from
// the overlay's worktrees, its override after them once activation has written
// it, and the overlay's variables in the environment. The override only makes
// sense with the worktree files, so it is never used with the main checkout's.
func Running(ctx context.Context, root string, stack config.Stack, o config.Overlay) (compose.Project, error) {
	st, err := PrepareOverlay(ctx, root, stack, o)
	if err != nil {
		return compose.Project{}, err
	}
	path := overridePath(root, o)
	if _, err := os.Stat(path); err == nil {
		st.Files = append(st.Files, path)
	} else if o.Activation != nil || !errors.Is(err, os.ErrNotExist) {
		return compose.Project{}, err
	}
	st.Env = append(st.Env, Env(root, o)...)
	return st, nil
}

type plan struct {
	project       compose.Project
	resolved      []byte
	base, defined map[string]bool
	changed       []string
}

// overlayConfigError is a problem with the overlay's own compose files, as
// opposed to the base stack's.
type overlayConfigError struct{ err error }

func (e overlayConfigError) Error() string { return e.err.Error() }

func newPlan(ctx context.Context, root string, stack config.Stack, o config.Overlay) (plan, error) {
	baseProject, err := PrepareBase(ctx, root, stack)
	if err != nil {
		return plan{}, err
	}
	base, err := compose.Resolved(ctx, baseProject)
	if err != nil {
		return plan{}, err
	}
	overlayProject, err := PrepareOverlay(ctx, root, stack, o)
	if err != nil {
		return plan{}, overlayConfigError{err}
	}
	resolved, err := compose.Resolved(ctx, overlayProject)
	if err != nil {
		return plan{}, overlayConfigError{fmt.Errorf("the overlay's compose files do not resolve: %w", err)}
	}
	p, err := compare(base, resolved, root, o)
	p.project = overlayProject
	return p, err
}

func compare(base, resolved []byte, root string, o config.Overlay) (plan, error) {
	baseDefs, err := serviceDefs(base)
	if err != nil {
		return plan{}, err
	}
	defs, err := serviceDefs(resolved)
	if err != nil {
		return plan{}, err
	}
	p := plan{resolved: resolved, base: keySet(baseDefs), defined: keySet(defs)}
	worktrees := RepoWorktrees(root, o)
	for name, def := range defs {
		if old, ok := baseDefs[name]; !ok || !reflect.DeepEqual(old, canonicalPaths(def, root, worktrees)) {
			p.changed = append(p.changed, name)
		}
	}
	sort.Strings(p.changed)
	return p, nil
}

// Compose resolves relative host paths against the checkout containing its first file.
func canonicalPaths(value any, root string, worktrees []workspace.Repo) any {
	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			v[k] = canonicalPaths(item, root, worktrees)
		}
	case []any:
		for i, item := range v {
			v[i] = canonicalPaths(item, root, worktrees)
		}
	case string:
		if filepath.IsAbs(v) {
			for _, wt := range worktrees {
				if path, ok := relocate(v, wt.Path, workspace.RepoPath(root, wt.Name)); ok {
					return path
				}
			}
		}
	}
	return value
}

func serviceDefs(data []byte) (map[string]any, error) {
	var parsed struct {
		Services map[string]any `json:"services"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("parse compose config: %w", err)
	}
	return parsed.Services, nil
}

func keySet[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

// RecordedServices returns the services an overlay recreated when it was
// activated. Without a readable record, the services mapped to its repos are
// used.
func RecordedServices(root string, stack config.Stack, o config.Overlay) []string {
	if o.Activation != nil {
		return slices.Clone(o.Activation.Services)
	}
	var names []string
	if err := store.ReadJSON(servicesPath(root, o.ID), &names); err != nil || names == nil {
		return MappedServices(stack, o)
	}
	return names
}

func MappedServices(stack config.Stack, o config.Overlay) []string {
	var services []string
	for _, r := range o.Repos {
		services = append(services, stack.ServicesOf(r.Repo)...)
	}
	return sortedUnique(services)
}

func keepDefined(names []string, defined map[string]bool) []string {
	var out []string
	for _, n := range names {
		if defined[n] {
			out = append(out, n)
		}
	}
	return out
}

func union(a, b []string) []string {
	return sortedUnique(slices.Concat(a, b))
}

func sortedUnique(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}
