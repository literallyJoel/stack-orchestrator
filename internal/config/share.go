package config

import (
	"encoding/json"
	"errors"
	"strings"
)

const overlayShareVersion = 1

// Only these fields can leave the workspace. Keep the share independent
// of saved env, annotations and activation state.
type overlayShare struct {
	Version int                `json:"stackOrchestratorOverlay"`
	Name    string             `json:"name"`
	Repos   []sharedRepoExport `json:"repos"`
}

type sharedRepoExport struct {
	// Origin identifies the repo, since folder names differ between people.
	Origin string `json:"origin,omitempty"`
	overlayRepoExport
}

type SharedOverlay struct {
	Name  string
	Repos []SharedRepo
}

// SharedRepo is a repo of a shared overlay. Its Repo is the folder name on the
// sharer's computer, and Origin its origin URL, "" when it had none.
type SharedRepo struct {
	Origin string
	OverlayRepo
}

// ShareOverlay returns an overlay as text to paste into a chat, with each
// repo's origin URL from origins. Steps run commands, so they are included
// only when includeSteps is set.
func ShareOverlay(o Overlay, origins map[string]string, includeSteps bool) (string, error) {
	share := overlayShare{Version: overlayShareVersion, Name: o.ID, Repos: make([]sharedRepoExport, 0, len(o.Repos))}
	for _, repo := range o.Repos {
		share.Repos = append(share.Repos, sharedRepoExport{Origin: origins[repo.Repo], overlayRepoExport: exportOverlayRepo(repo, includeSteps)})
	}
	b, err := json.MarshalIndent(share, "", "  ")
	return string(b), err
}

// ParseOverlayShare reads the text ShareOverlay gives. Text around it, such as
// a chat's code fence, is ignored, and so are fields it does not know.
func ParseOverlayShare(text string) (SharedOverlay, error) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	var share overlayShare
	if start < 0 || end < start || json.Unmarshal([]byte(text[start:end+1]), &share) != nil || share.Version < 1 {
		return SharedOverlay{}, errors.New("this is not a shared overlay. Paste the text that Share gave, from { to }")
	}
	if share.Version > overlayShareVersion {
		return SharedOverlay{}, errors.New("this overlay was shared from a newer version of Stack Orchestrator. Update to import it")
	}
	if strings.TrimSpace(share.Name) == "" || len(share.Repos) == 0 {
		return SharedOverlay{}, errors.New("the shared overlay needs a name and at least one repo")
	}
	out := SharedOverlay{Name: share.Name, Repos: make([]SharedRepo, 0, len(share.Repos))}
	for _, r := range share.Repos {
		if r.Branch == "" || r.Origin == "" && r.Repo == "" {
			return SharedOverlay{}, errors.New("each repo of a shared overlay needs a branch, and an origin or a name")
		}
		out.Repos = append(out.Repos, SharedRepo{Origin: r.Origin, OverlayRepo: OverlayRepo{
			Repo: r.Repo, Branch: r.Branch, Pre: importOverlaySteps(r.Pre), Post: importOverlaySteps(r.Post),
		}})
	}
	return out, nil
}

func importOverlaySteps(steps []overlayStepExport) Steps {
	var out Steps
	for _, step := range steps {
		out = append(out, Step(step))
	}
	return out
}
