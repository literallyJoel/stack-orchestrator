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
	return nil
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

func NewStackID(name string) string { return slug.Slug(name) }
