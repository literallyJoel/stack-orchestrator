// Package mapping suggests which repo each compose service runs its code from,
// so a stack starts with a sensible mapping instead of an empty one.
package mapping

import (
	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Candidate prefers the working directory's mount, then the build context.
// Images often set WORKDIR themselves, which Compose cannot see. In that
// case a single mounted repository is a useful default.
func Candidate(svc compose.Service, repos []workspace.Repo) []string {
	if svc.WorkingDir != "" {
		best := -1
		source := ""
		for _, m := range svc.Mounts {
			if fspath.Within(svc.WorkingDir, m.Target) && len(m.Target) > best {
				best = len(m.Target)
				source = m.Source
			}
		}
		if best >= 0 {
			if name, ok := repoHolding(source, repos); ok {
				return []string{name}
			}
		}
	}
	if svc.Context != "" {
		if name, ok := repoHolding(svc.Context, repos); ok {
			return []string{name}
		}
	}
	var mounted string
	for _, m := range svc.Mounts {
		name, ok := repoHolding(m.Source, repos)
		if !ok {
			continue
		}
		if mounted != "" && name != mounted {
			return []string{}
		}
		mounted = name
	}
	if mounted != "" {
		return []string{mounted}
	}
	return []string{}
}

func repoHolding(path string, repos []workspace.Repo) (string, bool) {
	best := -1
	name := ""
	for _, r := range repos {
		if fspath.Within(path, r.Path) && len(r.Path) > best {
			best = len(r.Path)
			name = r.Name
		}
	}
	return name, best >= 0
}
