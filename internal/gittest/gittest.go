// Package gittest creates git repositories for tests.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// NewRepo creates a repository on branch main with one commit at root/name.
func NewRepo(t testing.TB, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	Run(t, dir, "init", "-q", "-b", "main")
	Write(t, dir, "README", "x\n")
	Run(t, dir, "add", ".")
	Run(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func Write(t testing.TB, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Commit writes content to name in dir and commits it, and returns the commit.
func Commit(t testing.TB, dir, name, content string) string {
	t.Helper()
	Write(t, dir, name, content)
	Run(t, dir, "add", name)
	Run(t, dir, "commit", "-q", "-m", "change "+name)
	return Run(t, dir, "rev-parse", "HEAD")
}

var identity = []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}

// Identity lets git commands of the code under test make commits on a machine
// with no git identity configured.
func Identity(t testing.TB) {
	for _, kv := range identity {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
}

func Run(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) // #nosec G204 -- Git arguments and repository paths come from the tests that call this helper.
	cmd.Env = append(os.Environ(), identity...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
