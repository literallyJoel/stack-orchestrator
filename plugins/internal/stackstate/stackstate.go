// Package stackstate scopes the deployment plugins' persistent data.
// A stack ID is unique only within its workspace.
package stackstate

import (
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
)

func Current(appDir, stack string) (string, error) {
	root, err := config.ReadWorkspace(appDir)
	if err != nil {
		return "", err
	}
	return Key(root, stack), nil
}

func Key(root, stack string) string {
	return filepath.Clean(root) + "/" + stack
}

// Upgrade assigns entries written before workspaces were distinguished to
// the workspace selected on upgrade. Once assigned, they never follow a switch.
func Upgrade[T any](appDir string, entries map[string]T) (bool, error) {
	root, err := config.ReadWorkspace(appDir)
	if root == "" || err != nil {
		return false, err
	}
	changed := false
	for stack, value := range entries {
		if strings.Contains(stack, "/") {
			continue
		}
		entries[Key(root, stack)] = value
		delete(entries, stack)
		changed = true
	}
	return changed, nil
}
