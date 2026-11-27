// Package overlay manages overlays: sets of repo branches laid over the base
// stack. An overlay gets its own worktrees, a compose override that points the
// services mapped to its repos at those worktrees, and optional scripts.
package overlay

import (
	"encoding/json"
	"maps"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Override builds the compose override for an overlay from the stack's resolved
// configuration. Only services mapped to a repo the overlay uses are touched,
// and within them only build contexts and bind mounts that point into that
// repo's main checkout. Everything else keeps the base configuration.
//
// The result is JSON, which compose reads as YAML.
func Override(resolved []byte, stack config.Stack, root string, o config.Overlay) ([]byte, error) {
	var base struct {
		Services map[string]struct {
			Build *struct {
				Context string `json:"context"`
			} `json:"build"`
			Volumes []map[string]any `json:"volumes"`
		} `json:"services"`
	}
	if err := json.Unmarshal(resolved, &base); err != nil {
		return nil, err
	}

	type svcOverride struct {
		Build   map[string]string `json:"build,omitempty"`
		Volumes []map[string]any  `json:"volumes,omitempty"`
	}
	services := map[string]*svcOverride{}
	get := func(name string) *svcOverride {
		if services[name] == nil {
			services[name] = &svcOverride{}
		}
		return services[name]
	}

	for _, wt := range RepoWorktrees(root, o) {
		mainPath := workspace.RepoPath(root, wt.Name)
		for _, svc := range stack.ServicesOf(wt.Name) {
			def, ok := base.Services[svc]
			if !ok {
				continue
			}
			if def.Build != nil {
				if rewritten, ok := relocate(def.Build.Context, mainPath, wt.Path); ok {
					get(svc).Build = map[string]string{"context": rewritten}
				}
			}
			for _, v := range def.Volumes {
				src, _ := v["source"].(string)
				if v["type"] != "bind" {
					continue
				}
				rewritten, ok := relocate(src, mainPath, wt.Path)
				if !ok {
					continue
				}
				moved := maps.Clone(v)
				moved["source"] = rewritten
				get(svc).Volumes = append(get(svc).Volumes, moved)
			}
		}
	}

	return json.MarshalIndent(map[string]any{"services": services}, "", "  ")
}

func relocate(path, from, to string) (string, bool) {
	rel, ok := fspath.Relative(path, from)
	if !ok {
		return "", false
	}
	return filepath.Join(to, rel), true
}
