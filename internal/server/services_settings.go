package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/mapping"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

type SettingsService struct{ d *Deps }

type SettingsView struct {
	WorkspaceRoot   string                         `json:"workspaceRoot"`
	ActiveStackID   string                         `json:"activeStackId"`
	Stacks          []config.Stack                 `json:"stacks"`
	ActiveOverlayID string                         `json:"activeOverlayId"`
	RepoTags        map[string][]string            `json:"repoTags,omitempty"`
	OverlayTags     map[string][]string            `json:"overlayTags,omitempty"`
	CheckTags       map[string]map[string][]string `json:"checkTags,omitempty"`
	// Overlays lists every overlay, most recently run first.
	Overlays []OverlaySummary `json:"overlays"`
	// PreviousOverlayID is what the active stack ran from before its latest
	// overlay switch: an overlay ID, or "" for the main checkouts. It is nil
	// when there is nothing to go back to.
	PreviousOverlayID *string `json:"previousOverlayId"`
}

// OverlaySummary is the part of an overlay that choosing between them needs.
type OverlaySummary struct {
	ID string `json:"id"`
	// LastActive is when the overlay last ran, in Unix seconds, or 0 if never.
	LastActive int64 `json:"lastActive"`
	// Temporary is true for a temporary overlay, which ends with its worktrees.
	// ReturnTo is the run it goes back to, "" for the main checkouts.
	Temporary bool   `json:"temporary,omitempty"`
	ReturnTo  string `json:"returnTo,omitempty"`
}

func overlaySummaries(set config.Settings) []OverlaySummary {
	out := make([]OverlaySummary, 0, len(set.Overlays))
	for _, o := range set.RecentOverlays() {
		out = append(out, OverlaySummary{ID: o.ID, LastActive: set.OverlayLastActive[o.ID], Temporary: o.Temporary != nil, ReturnTo: returnTo(o)})
	}
	return out
}

// Get returns the current settings. Without a workspace it returns empty
// settings, so the UI can show setup.
func (s *SettingsService) Get() (SettingsView, error) {
	root, err := config.ReadWorkspace(s.d.AppDir)
	if err != nil || root == "" {
		return SettingsView{Stacks: []config.Stack{}, Overlays: []OverlaySummary{}}, err
	}
	set, err := config.LoadSettings(root)
	if err != nil {
		return SettingsView{}, err
	}
	// Clients expect a list even for stacks saved before profiles were configured.
	for i := range set.Stacks {
		if set.Stacks[i].Profiles == nil {
			set.Stacks[i].Profiles = []string{}
		}
	}
	var previous *string
	if id, ok := set.Previous(set.ActiveStackID); ok {
		previous = &id
	}
	return SettingsView{
		Overlays:          overlaySummaries(set),
		PreviousOverlayID: previous,
		WorkspaceRoot:     root,
		ActiveStackID:     set.ActiveStackID,
		Stacks:            set.Stacks,
		ActiveOverlayID:   set.ActiveOverlayID,
		RepoTags:          set.RepoTags,
		OverlayTags:       set.OverlayTags,
		CheckTags:         set.CheckTags,
	}, nil
}

// ExportData returns a shareable copy of the workspace settings, as JSON. The
// client saves it where the user chooses.
func (s *SettingsService) ExportData(includeAutomation bool) (string, error) {
	root, err := s.d.root()
	if err != nil {
		return "", err
	}
	data, err := config.Export(root, includeAutomation)
	return string(data), err
}

// SetWorkspaceRoot records the workspace folder. Settings already stored
// there are picked up automatically.
func (s *SettingsService) SetWorkspaceRoot(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", path)
	}
	return s.d.overlays.change(func() error {
		err := config.WriteWorkspace(s.d.AppDir, path)
		if err == nil {
			s.d.approvals.Invalidate()
		}
		return s.d.settingsChanged(err)
	})
}

func (s *SettingsService) ComposeProfiles(files []string) ([]string, error) {
	ctx, cancel := requestContext()
	defer cancel()
	return compose.Profiles(ctx, files)
}

type StackFiles struct {
	Profiles []string `json:"profiles"`
	// Services are the services the files define with every profile enabled,
	// then those only an overlay's branch defines.
	Services []FileService `json:"services"`
	// Skipped says why an overlay's services could not be read, such as a
	// worktree that no longer exists.
	Skipped []string `json:"skipped"`
}

// FileService is one service of a stack's files, with the repo its code
// probably comes from.
type FileService struct {
	Name      string   `json:"name"`
	Built     bool     `json:"built"`
	Suggested []string `json:"suggested"`
	// Overlay names the overlay whose branch defines the service, when the
	// stack's own files do not.
	Overlay string `json:"overlay,omitempty"`
}

// DescribeFiles reads the stack's compose files, and those of each overlay's
// branches, so the stack form can map every service to repos. The stack is the
// one being edited, so it need not be saved yet.
func (s *SettingsService) DescribeFiles(st config.Stack) (StackFiles, error) {
	res := StackFiles{Profiles: []string{}, Services: []FileService{}, Skipped: []string{}}
	if len(st.ComposeFiles) == 0 {
		return res, nil
	}
	if st.ProjectName == "" {
		st.ProjectName = config.DefaultProjectName(st.ComposeFiles)
	}
	root, set, err := s.d.settings()
	if err != nil {
		return res, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	base, err := overlay.PrepareBase(ctx, root, st)
	if err != nil {
		return res, err
	}
	repos, err := workspace.Discover(root)
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	add := func(p compose.Project, overlayID string, locations []workspace.Repo) error {
		profiles, svcs, err := compose.StackServices(ctx, p)
		if err != nil {
			return err
		}
		if overlayID == "" {
			res.Profiles = profiles
		}
		for _, svc := range svcs {
			if seen[svc.Name] {
				continue
			}
			seen[svc.Name] = true
			res.Services = append(res.Services, FileService{
				Name:      svc.Name,
				Built:     svc.Context != "",
				Suggested: mapping.Candidate(svc, locations),
				Overlay:   overlayID,
			})
		}
		return nil
	}
	if err := add(base, "", repos); err != nil {
		return res, err
	}
	for _, o := range set.Overlays {
		swapped, err := overlay.PrepareOverlay(ctx, root, st, o)
		if err == nil {
			err = add(swapped, o.ID, append(repos, overlay.RepoWorktrees(root, o)...))
		}
		if err != nil {
			res.Skipped = append(res.Skipped, o.ID+": "+err.Error())
		}
	}
	return res, nil
}

// SaveStack creates or updates a stack. Compose is asked to read the files
// first, so a broken stack is rejected before it is saved.
func (s *SettingsService) SaveStack(st config.Stack) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	ctx, cancel := requestContext()
	defer cancel()
	_, err = s.d.saveStack(ctx, root, st, nil)
	return err
}

// saveStack validates a candidate before committing it. For a partial update,
// check verifies the definition still matches the state the patch was based on.
func (d *Deps) saveStack(ctx context.Context, root string, st config.Stack, check func(*config.Settings) error) (config.Stack, error) {
	release, err := d.overlays.reserve()
	if err != nil {
		return config.Stack{}, err
	}
	defer release()
	if st.ProjectName == "" {
		st.ProjectName = config.DefaultProjectName(st.ComposeFiles)
	}
	if st.Profiles == nil {
		st.Profiles = []string{}
	}
	if err := st.Validate(); err != nil {
		return config.Stack{}, err
	}
	for _, f := range st.ComposeFiles {
		if _, err := os.Stat(f); err != nil {
			return config.Stack{}, err
		}
	}
	for svc, repos := range st.ServiceRepos {
		for _, r := range repos {
			if _, err := workspace.Find(root, r); err != nil {
				return config.Stack{}, fmt.Errorf("service %s: %w", svc, err)
			}
		}
	}
	base, err := overlay.PrepareBase(ctx, root, st)
	if err != nil {
		return config.Stack{}, err
	}
	if _, err := compose.Services(ctx, base); err != nil {
		return config.Stack{}, err
	}
	err = d.updateSettings(root, func(set *config.Settings) error {
		if check != nil {
			if err := check(set); err != nil {
				return err
			}
		}
		if st.ID == "" {
			st.ID = set.NewStackID(st.Name)
		}
		current, err := set.FindStack(st.ID)
		if current.Name != st.Name {
			for _, other := range set.Stacks {
				if other.ID != st.ID && strings.EqualFold(strings.TrimSpace(other.Name), strings.TrimSpace(st.Name)) {
					return fmt.Errorf("a stack named %q already exists. Choose a different name or edit that stack", other.Name)
				}
			}
		}
		if err == nil {
			if st.Checks == nil {
				st.Checks = current.Checks
			}
			if st.ServiceTags == nil {
				st.ServiceTags = current.ServiceTags
			}
			if st.GateOrder == nil {
				st.GateOrder = current.GateOrder
			}
			// The stack form does not edit strategies.
			if st.Strategies == nil {
				st.Strategies, st.StrategyFallback = current.Strategies, current.StrategyFallback
			}
			// The stack form sends the endpoints the dashboard probes only once
			// they are edited: none keeps them, and an empty list clears them.
			if st.Endpoints == nil {
				st.Endpoints, st.EndpointsOnly = current.Endpoints, current.EndpointsOnly
			}
		}
		set.PutStack(st)
		if set.ActiveStackID == "" {
			set.ActiveStackID = st.ID
		}
		return nil
	})
	return st, err
}

// DeleteStack removes a stack definition. Containers and files are untouched.
func (s *SettingsService) DeleteStack(id string) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	return s.d.overlays.change(func() error {
		return s.d.updateSettings(root, func(set *config.Settings) error {
			if set.ActiveOverlayID != "" && set.ActiveStackID == id {
				return errors.New("deactivate the overlay before deleting its stack")
			}
			set.RemoveStack(id)
			return nil
		})
	})
}

func (s *SettingsService) SetActiveStack(id string) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	return s.d.overlays.change(func() error {
		return s.d.updateSettings(root, func(set *config.Settings) error {
			if set.ActiveOverlayID != "" {
				return errors.New("deactivate the overlay before changing stacks")
			}
			if _, err := set.FindStack(id); err != nil {
				return err
			}
			set.ActiveStackID = id
			return nil
		})
	})
}
