package overlay

import (
	"sort"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
)

// Env returns an overlay's variables as KEY=VALUE pairs, sorted by key, with
// placeholders filled in. {overlay} is the overlay's folder, and
// {worktree:<repo>} is that repo's worktree. Placeholders keep an overlay's
// settings valid on any machine, because the paths are worked out here.
func Env(root string, o config.Overlay) []string {
	keys := make([]string, 0, len(o.Env))
	for k := range o.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+expand(root, o, o.Env[k]))
	}
	return out
}

func expand(root string, o config.Overlay, value string) string {
	value = strings.ReplaceAll(value, "{overlay}", Dir(root, o.ID))
	for _, r := range o.Repos {
		value = strings.ReplaceAll(value, "{worktree:"+r.Repo+"}", WorktreePath(root, o.ID, r.Repo))
	}
	return value
}
