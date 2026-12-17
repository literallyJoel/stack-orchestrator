package overlay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// copyIgnored copies the git-ignored entries of the main checkout into a new
// worktree. Those are the files a checkout does not carry, such as local config,
// certificates and dependencies. Each top-level entry is copied with cp -c,
// which clones files on APFS at no extra space, and falls back to a plain copy
// elsewhere. Files the worktree already has are never overwritten.
func copyIgnored(ctx context.Context, repo, target string, log func(string)) error {
	out, err := workspace.Git(ctx, repo, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\x00") {
		entry := strings.TrimSuffix(line, "/")
		if entry == "" || slices.Contains(strings.Split(entry, "/"), "node_modules") {
			continue
		}
		dst := filepath.Join(target, entry)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		src := filepath.Join(repo, entry)
		if err := jobs.Command(repo, nil, "cp", "-cRpn", src, dst)(ctx, log); err != nil {
			if err := jobs.Command(repo, nil, "cp", "-Rpn", src, dst)(ctx, log); err != nil {
				return fmt.Errorf("%s: %w", entry, err)
			}
		}
	}
	return nil
}
