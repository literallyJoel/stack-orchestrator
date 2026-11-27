package workspace

import (
	"context"
	"fmt"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// Checkpoint keeps a named restore point for staged, unstaged and untracked changes.
func Checkpoint(path, label string) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		name := fmt.Sprintf("orchestrator checkpoint %s %s", label, time.Now().Format("2006-01-02 15:04:05"))
		saved, err := stashAll(ctx, path, name, log)
		if err != nil {
			return fmt.Errorf("checkpoint failed: %w", err)
		}
		if saved == "" {
			log("nothing to checkpoint")
			return nil
		}
		if err := saved.restore(ctx, path, log); err != nil {
			return fmt.Errorf("checkpointed, but restoring the working tree failed; your changes are in the stash as %q (git stash list): %w", name, err)
		}
		log("checkpoint kept in the stash list as: " + name)
		return nil
	}
}
