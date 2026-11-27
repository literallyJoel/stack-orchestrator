// Package editor opens worktrees in Visual Studio Code, on this computer or on
// a remote server through VS Code's Remote - SSH.
package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

// macCode is the code command inside the VS Code app on macOS, which works
// without the command being installed on the PATH.
const macCode = "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code"

// Open opens path, on this computer, in VS Code. On macOS it uses `open -a`,
// which works without the `code` shell command being installed; elsewhere it
// uses the `code` command that VS Code's packages install.
func Open(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("%s does not exist", path)
	}
	name, args := "open", []string{"-a", "Visual Studio Code", path}
	if runtime.GOOS != "darwin" {
		bin, err := code()
		if err != nil {
			return err
		}
		name, args = bin, []string{path}
	}
	if _, err := sysenv.Output(ctx, "", nil, name, args...); err != nil {
		return fmt.Errorf("open VS Code: %w", err)
	}
	return nil
}

// OpenRemote opens path on the SSH host in VS Code, with its Remote - SSH
// extension, which signs in with the same SSH settings the app uses.
func OpenRemote(ctx context.Context, host, path string) error {
	bin, err := code()
	if err != nil {
		return err
	}
	if _, err := sysenv.Output(ctx, "", nil, bin, "--remote", "ssh-remote+"+host, path); err != nil {
		return fmt.Errorf("open VS Code: %w", err)
	}
	return nil
}

func code() (string, error) {
	if bin, ok := sysenv.LookPath("code"); ok {
		return bin, nil
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat(macCode); err == nil {
			return macCode, nil
		}
	}
	return "", errors.New("open VS Code: the code command was not found. Install VS Code, or add its code command to your PATH")
}
