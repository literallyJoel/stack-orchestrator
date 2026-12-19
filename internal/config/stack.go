package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/endpoints"
	"github.com/literallyJoel/stack-orchestrator/pkg/naming"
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
	// Endpoints are HTTP endpoints the dashboard probes besides those found in
	// the stack's compose files, or in place of them with EndpointsOnly.
	Endpoints []Endpoint `json:"endpoints,omitempty"`
	// EndpointsOnly turns the discovery of endpoints off, so only Endpoints are probed.
	EndpointsOnly bool `json:"endpointsOnly,omitempty"`
}

// Endpoint is an HTTP endpoint to probe. A URL that discovery also finds gets
// this name and expected status instead.
type Endpoint struct {
	// URL is http or https, with a host, and holds no credentials.
	URL string `json:"url"`
	// Name is shown for it; it defaults to the host and path.
	Name string `json:"name,omitempty"`
	// ExpectedStatus is the status code that counts as up, from 100 to 599. By
	// default any below 500 does.
	ExpectedStatus int `json:"expectedStatus,omitempty"`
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
	if err := validateEndpoints(s.Endpoints); err != nil {
		return err
	}
	return ValidateChecks(s.Checks)
}

// maxEndpoints bounds the endpoints a stack lists.
const maxEndpoints = 24

func validateEndpoints(list []Endpoint) error {
	if len(list) > maxEndpoints {
		return fmt.Errorf("a stack may list at most %d endpoints", maxEndpoints)
	}
	for _, e := range list {
		if err := endpoints.ValidURL(e.URL); err != nil {
			return err
		}
		if e.ExpectedStatus != 0 && (e.ExpectedStatus < 100 || e.ExpectedStatus > 599) {
			return fmt.Errorf("endpoint %q: the expected status must be from 100 to 599", e.URL)
		}
	}
	return nil
}

// DefaultProjectName is the compose project name Docker Compose would choose
// for files: the name of the folder holding the first file. Using the same
// default keeps existing volumes, which are named after the project.
func DefaultProjectName(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return naming.Slug(filepath.Base(filepath.Dir(files[0])))
}

// NewStackID keeps names that share a slug distinct. The empty ID is
// reserved for a workspace with no selection.
func (s Settings) NewStackID(name string) string {
	base := naming.Slug(name)
	if base == "" || base == "." || base == ".." {
		base = "stack"
	}
	id := base
	for n := 2; slices.ContainsFunc(s.Stacks, func(st Stack) bool { return st.ID == id }); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
