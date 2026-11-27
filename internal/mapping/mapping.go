// Package mapping suggests which repo each compose service runs its code from,
// so a stack starts with a sensible mapping instead of an empty one.
package mapping

import (
	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Candidate suggests the repo a service runs its code from. The code is the
// bind mount at the service's working directory, so that mount's repo wins.
// Without one, the repo holding the build context is used. An empty result means
// no repo was found.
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
