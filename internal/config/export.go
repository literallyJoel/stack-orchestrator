package config

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
)

// These types allowlist the fields shared outside the app. Keep them separate
// from the stored settings so new local fields cannot leak into exports.
type workspaceExport struct {
	Version     int                            `json:"version"`
	Stacks      []stackExport                  `json:"stacks"`
	Overlays    []overlayExport                `json:"overlays"`
	RepoTags    map[string][]string            `json:"repoTags,omitempty"`
	OverlayTags map[string][]string            `json:"overlayTags,omitempty"`
	CheckTags   map[string]map[string][]string `json:"checkTags,omitempty"`
}

type stackExport struct {
	ID                  string              `json:"id"`
	Name                string              `json:"name"`
	ProjectName         string              `json:"projectName"`
	ComposeFiles        []string            `json:"composeFiles"`
	OmittedComposeFiles int                 `json:"omittedComposeFiles,omitempty"`
	Profiles            []string            `json:"profiles,omitempty"`
	ServiceRepos        map[string][]string `json:"serviceRepos,omitempty"`
	ServiceTags         map[string][]string `json:"serviceTags,omitempty"`
	ComposeHook         string              `json:"composeHook,omitempty"`
	Checks              []checkExport       `json:"checks,omitempty"`
}

type checkExport struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Warning bool             `json:"warning,omitempty"`
	Run     string           `json:"run,omitempty"`
	Hint    string           `json:"hint,omitempty"`
	Fixes   []checkFixExport `json:"fixes,omitempty"`
}

type checkFixExport struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Run   string `json:"run"`
}

type overlayExport struct {
	ID    string              `json:"id"`
	Repos []overlayRepoExport `json:"repos"`
}

type overlayRepoExport struct {
	Repo   string              `json:"repo"`
	Branch string              `json:"branch"`
	Pre    []overlayStepExport `json:"pre,omitempty"`
	Post   []overlayStepExport `json:"post,omitempty"`
}

type overlayStepExport struct {
	Name string `json:"name"`
	Run  string `json:"run"`
}

func shareableSettings(root string, settings Settings, includeAutomation bool) workspaceExport {
	out := workspaceExport{
		Version:     1,
		Stacks:      make([]stackExport, 0, len(settings.Stacks)),
		Overlays:    make([]overlayExport, 0, len(settings.Overlays)),
		RepoTags:    settings.RepoTags,
		OverlayTags: settings.OverlayTags,
		CheckTags:   settings.CheckTags,
	}
	for _, stack := range settings.Stacks {
		item := stackExport{
			ID:           stack.ID,
			Name:         stack.Name,
			ProjectName:  stack.ProjectName,
			ComposeFiles: []string{},
			Profiles:     stack.Profiles,
			ServiceRepos: stack.ServiceRepos,
			ServiceTags:  stack.ServiceTags,
		}
		if includeAutomation {
			item.ComposeHook = stack.ComposeHook
		}
		for _, file := range stack.ComposeFiles {
			relative, ok := fspath.Relative(file, root)
			if !ok || relative == "." {
				item.OmittedComposeFiles++
				continue
			}
			item.ComposeFiles = append(item.ComposeFiles, filepath.ToSlash(relative))
		}
		for _, check := range stack.Checks {
			export := checkExport{ID: check.ID, Name: check.Name, Warning: check.Warning}
			if includeAutomation {
				export.Run, export.Hint = check.Run, check.Hint
				for _, fix := range check.Fixes {
					export.Fixes = append(export.Fixes, checkFixExport(fix))
				}
			}
			item.Checks = append(item.Checks, export)
		}
		out.Stacks = append(out.Stacks, item)
	}
	for _, overlay := range settings.Overlays {
		if overlay.Temporary != nil {
			continue
		}
		item := overlayExport{ID: overlay.ID, Repos: make([]overlayRepoExport, 0, len(overlay.Repos))}
		for _, repo := range overlay.Repos {
			item.Repos = append(item.Repos, exportOverlayRepo(repo, includeAutomation))
		}
		out.Overlays = append(out.Overlays, item)
	}
	return out
}

// exportOverlayRepo is a repo of an overlay as it is shared, with its steps
// only when includeSteps is set, since they run commands.
func exportOverlayRepo(repo OverlayRepo, includeSteps bool) overlayRepoExport {
	export := overlayRepoExport{Repo: repo.Repo, Branch: repo.Branch}
	if includeSteps {
		export.Pre = exportOverlaySteps(repo.Pre)
		export.Post = exportOverlaySteps(repo.Post)
	}
	return export
}

func exportOverlaySteps(steps Steps) []overlayStepExport {
	var out []overlayStepExport
	for _, step := range steps {
		out = append(out, overlayStepExport(step))
	}
	return out
}

// Export returns the shareable workspace metadata as the JSON a settings file holds.
func Export(root string, includeAutomation bool) ([]byte, error) {
	settings, err := LoadSettings(root)
	if err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(shareableSettings(root, settings, includeAutomation), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ExportDestination checks that destination is outside Stack Orchestrator's
// settings folders, so an export cannot replace saved settings, and returns it
// with its folder's symlinks resolved.
func ExportDestination(root, appDir, destination string) (string, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return "", err
	}
	protected := []string{appDir}
	if root != "" {
		protected = append(protected, StateDir(root))
	}
	for _, dir := range protected {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil && fspath.Within(parent, resolved) {
			return "", errors.New("choose a location outside Stack Orchestrator's settings folders")
		}
	}
	return filepath.Join(parent, filepath.Base(destination)), nil
}
