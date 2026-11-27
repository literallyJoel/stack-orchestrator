package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// Hook is a user-configured command and the workspace context it receives.
type Hook struct {
	Command   string            `json:"-"`
	Workspace string            `json:"workspace"`
	Overlay   string            `json:"overlay,omitempty"`
	Worktrees map[string]string `json:"worktrees,omitempty"`
	Branches  map[string]string `json:"branches,omitempty"`
}

type hookInput struct {
	*Hook
	Project  string   `json:"project"`
	Files    []string `json:"files"`
	Profiles []string `json:"profiles"`
}

type hookResult struct {
	Files          []string            `json:"files"`
	Environment    map[string]string   `json:"environment"`
	SecretCommands map[string][]string `json:"secretCommands"`
}

// Prepare resolves the hook once for a project operation. Credentials are
// acquired separately so Compose inspection can work without signing in.
func Prepare(ctx context.Context, st Project) (Project, error) {
	if st.Hook == nil || len(st.Files) == 0 {
		return st, nil
	}
	hook := st.Hook
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := sysenv.Command(ctx, workDir(st), st.Env, "sh", "-c", hook.Command)
	input, err := json.Marshal(hookInput{hook, st.Name, st.Files, st.Profiles})
	if err != nil {
		return Project{}, fmt.Errorf("compose hook: %w", err)
	}
	cmd.Stdin = bytes.NewReader(input)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return Project{}, fmt.Errorf("compose hook: %w", ctx.Err())
		}
		return Project{}, fmt.Errorf("compose hook failed: %w", err)
	}
	var result *hookResult
	if err := json.Unmarshal(out, &result); err != nil || result == nil {
		return Project{}, fmt.Errorf("compose hook must return a JSON object")
	}
	st.Hook = nil
	st.Files = slices.Clone(st.Files)
	for _, path := range result.Files {
		if path == "" {
			return Project{}, fmt.Errorf("compose hook returned an empty file path")
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(workDir(st), path)
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return Project{}, fmt.Errorf("compose hook file %q is missing or is not a regular file", path)
		}
		st.Files = append(st.Files, path)
	}
	st.Env = slices.Clone(st.Env)
	for name, value := range result.Environment {
		if !sysenv.ValidName(name) || strings.ContainsRune(value, 0) {
			return Project{}, fmt.Errorf("compose hook returned an invalid environment entry")
		}
		st.Env = append(st.Env, name+"="+value)
	}
	for name, args := range result.SecretCommands {
		if !sysenv.ValidName(name) || len(args) == 0 || args[0] == "" {
			return Project{}, fmt.Errorf("compose hook returned an invalid secret command")
		}
	}
	st.secretCommands = result.SecretCommands
	return st, nil
}

// WithSecrets supplies runtime credentials only to the Compose operation.
func WithSecrets(ctx context.Context, st Project) (Project, error) {
	if len(st.secretCommands) == 0 {
		return st, nil
	}
	st.Env = slices.Clone(st.Env)
	commandEnv := st.Env
	for name, args := range st.secretCommands {
		out, err := readSecret(ctx, workDir(st), commandEnv, args)
		if err != nil {
			return Project{}, fmt.Errorf("compose secret %s: %w", name, err)
		}
		st.Env = append(st.Env, name+"="+out)
		st.secrets = append(st.secrets, out)
	}
	st.secretCommands = nil
	return st, nil
}

func readSecret(ctx context.Context, dir string, env []string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := sysenv.Command(ctx, dir, env, args[0], args[1:]...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("credential command failed; check its configuration and sign-in")
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")
	if value == "" || strings.ContainsAny(value, "\x00\r\n") {
		return "", fmt.Errorf("credential command must return one non-empty line")
	}
	return value, nil
}

// Redact removes values supplied by secret commands from diagnostic output.
func (st Project) Redact(line string) string {
	for _, value := range st.secrets {
		line = strings.ReplaceAll(line, value, "[redacted]")
	}
	return line
}
