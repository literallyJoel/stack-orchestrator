package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/naming"
)

// Check is a local diagnostic with optional noninteractive repairs.
type Check struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Run     string     `json:"run"`
	Warning bool       `json:"warning,omitempty"`
	Hint    string     `json:"hint,omitempty"`
	Fixes   []CheckFix `json:"fixes,omitempty"`
}

type CheckFix struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Run   string `json:"run"`
}

// EqualChecks treats absent lists and empty lists alike, as settings omit both on disk.
func EqualChecks(a, b []Check) bool {
	return slices.EqualFunc(a, b, func(x, y Check) bool {
		return x.ID == y.ID && x.Name == y.Name && x.Run == y.Run &&
			x.Warning == y.Warning && x.Hint == y.Hint && slices.Equal(x.Fixes, y.Fixes)
	})
}

func ValidateChecks(checks []Check) error {
	seen := make(map[string]bool, len(checks))
	for _, check := range checks {
		if check.ID == "" || naming.Slug(check.ID) != check.ID {
			return fmt.Errorf("check ID %q must use lowercase letters, numbers, or hyphens", check.ID)
		}
		if seen[check.ID] {
			return fmt.Errorf("duplicate check ID %q", check.ID)
		}
		if strings.TrimSpace(check.Name) == "" || strings.TrimSpace(check.Run) == "" {
			return fmt.Errorf("check %q needs a name and a command", check.ID)
		}
		fixIDs := make(map[string]bool, len(check.Fixes))
		for _, fix := range check.Fixes {
			if fix.ID == "" || naming.Slug(fix.ID) != fix.ID {
				return fmt.Errorf("check %q fix ID %q must use lowercase letters, numbers, or hyphens", check.ID, fix.ID)
			}
			if fixIDs[fix.ID] {
				return fmt.Errorf("check %q has duplicate fix ID %q", check.ID, fix.ID)
			}
			if strings.TrimSpace(fix.Label) == "" || strings.TrimSpace(fix.Run) == "" {
				return fmt.Errorf("check %q fix %q needs a label and a command", check.ID, fix.ID)
			}
			fixIDs[fix.ID] = true
		}
		seen[check.ID] = true
	}
	return nil
}
