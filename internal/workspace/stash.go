package workspace

import (
	"context"
	"crypto/rand"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

type savedStash string

// All linked worktrees share refs/stash. Locate our entry by its unique message,
// including when another worktree pushed a stash while this command ran.
func stashAll(ctx context.Context, path, message string, log func(string)) (savedStash, error) {
	token := rand.Text()
	out, err := Git(ctx, path, "stash", "push", "--include-untracked", "-m", message+" ["+token+"]")
	jobs.LogLines(out, log)
	if err != nil {
		return "", err
	}
	oid, err := Git(context.WithoutCancel(ctx), path, "stash", "list", "-1", "--format=%H", "--grep-reflog="+token)
	return savedStash(strings.TrimSpace(oid)), err
}

func (s savedStash) restore(ctx context.Context, path string, log func(string)) error {
	out, err := Git(ctx, path, "stash", "apply", "--index", string(s))
	jobs.LogLines(out, log)
	return err
}

// Git can drop a stash by its shifting reflog position only. When the log
// contains just our entry, compare-and-delete the ref by object ID instead.
func (s savedStash) release(ctx context.Context, path string, log func(string)) {
	entries, err := Git(ctx, path, "stash", "list", "-2", "--format=%H")
	if err == nil && strings.TrimSpace(entries) == string(s) {
		if _, err = Git(ctx, path, "update-ref", "-d", "refs/stash", string(s)); err == nil {
			return
		}
	}
	log("local changes restored; keeping the update stash " + string(s) + " to preserve the shared stash history")
}
