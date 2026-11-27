// Package workspace discovers git repositories under a workspace root and
// reads their state. Git is invoked through the git CLI so results match what
// developers see in their own terminals.
package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Repo is a git checkout directly under the workspace root.
type Repo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func RepoPath(root, name string) string { return filepath.Join(root, name) }

// Discover lists directories directly under root that contain a .git entry.
// Hidden directories are skipped, so worktree folders are never taken for repos.
func Discover(root string) ([]Repo, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := RepoPath(root, e.Name())
		if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
			repos = append(repos, Repo{Name: e.Name(), Path: p})
		}
	}

	return repos, nil
}

func Find(root, name string) (Repo, error) {
	repos, err := Discover(root)
	if err != nil {
		return Repo{}, err
	}
	for _, r := range repos {
		if r.Name == name {
			return r, nil
		}
	}
	return Repo{}, fmt.Errorf("%s is not a repo in the workspace", name)
}

// gitEnv disables git's prompts. The app has no terminal to answer them, so a
// credential prompt fails the command instead of hanging it.
var gitEnv = []string{"GIT_TERMINAL_PROMPT=0"}

// Git runs git in dir and returns stdout. Stderr is folded into the error.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	return sysenv.Output(ctx, dir, gitEnv, "git", args...)
}

// GitJob runs git in dir as a job, streaming its output.
func GitJob(dir string, args ...string) jobs.Func {
	return jobs.Command(dir, gitEnv, "git", args...)
}
