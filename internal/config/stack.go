package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/slug"
)

type Stack struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ComposeFiles []string `json:"composeFiles"`
	ProjectName  string   `json:"projectName"`
	// Profiles are compose profiles to enable. Services in a profile are left
	// out of the stack unless their profile is listed here.
	Profiles []string `json:"profiles"`
	// ComposeHook is an optional shell command that supplies extra Compose inputs.
	ComposeHook string `json:"composeHook,omitempty"`
	// ServiceRepos maps a service name to the workspace repos its code comes
	// from. It is set by the user: compose files do not say which repo a
	// service's mounted code belongs to.
	ServiceRepos map[string][]string `json:"serviceRepos"`
	// ServiceTags maps service names to display tags. Slash-separated paths nest tags.
	ServiceTags map[string][]string `json:"serviceTags,omitempty"`
	Checks      []Check             `json:"checks,omitempty"`
	// GateOrder is the user's order of plugin gates at each gate point, by
	// plugin ID, overriding the order the plugins declare.
	GateOrder map[string][]string `json:"gateOrder,omitempty"`
	// Strategies maps a service to the plugin whose swap strategy replaces its
	// containers. A service left out is recreated.
	Strategies map[string]string `json:"strategies,omitempty"`
	// StrategyFallback is whether a service whose strategy cannot run is
	// recreated without asking.
	StrategyFallback bool `json:"strategyFallback,omitempty"`
}

func (s Stack) ServicesOf(repo string) []string {
	var out []string
	for svc, repos := range s.ServiceRepos {
		if slices.Contains(repos, repo) {
			out = append(out, svc)
		}
	}
	return out
}

// Repos lists the workspace repos the stack's services come from, sorted.
func (s Stack) Repos() []string {
	var names []string
	for _, repos := range s.ServiceRepos {
		names = append(names, repos...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Validate checks the fields of a stack. The compose files are checked when
// the stack is saved.
func (s Stack) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("stack name is required")
	}
	if len(s.ComposeFiles) == 0 {
		return errors.New("add at least one compose file")
	}
	for _, f := range s.ComposeFiles {
		if !filepath.IsAbs(f) {
			return fmt.Errorf("compose file %q must be an absolute path", f)
		}
	}
	if s.ProjectName == "" {
		return errors.New("project name is required")
	}
	return ValidateChecks(s.Checks)
}

// DefaultProjectName is the compose project name Docker Compose would choose
// for files: the name of the folder holding the first file. Using the same
// default keeps existing volumes, which are named after the project.
func DefaultProjectName(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return slug.Slug(filepath.Base(filepath.Dir(files[0])))
}

// NewStackID keeps names that share a slug distinct. The empty ID is
// reserved for a workspace with no selection.
func (s Settings) NewStackID(name string) string {
	base := slug.Slug(name)
	if base == "" || base == "." || base == ".." {
		base = "stack"
	}
	id := base
	for n := 2; slices.ContainsFunc(s.Stacks, func(st Stack) bool { return st.ID == id }); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
