package workspace

import (
	"context"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

func FastForwardBlocker(st RepoStatus, stash bool) string {
	switch {
	case st.Error != "":
		return "the repo could not be read: " + st.Error
	case st.Branch == "":
		return "the checkout is detached, so there is no branch to update"
	case st.Conflicted > 0:
		return "resolve the merge conflicts before updating"
	case st.Changed > 0 && !stash:
		return fmt.Sprintf("it has %d uncommitted change(s); commit or stash them first", st.Changed)
	case st.Ahead > 0 && st.Behind > 0:
		return "it has diverged from upstream, so a fast-forward is not possible"
	case st.Behind == 0:
		return "it is not behind upstream"
	}
	return ""
}

// FastForward pulls a checkout from upstream without a merge. With stash set, the
// uncommitted changes, untracked files included, are stashed first and
// reapplied afterwards. If reapplying conflicts, the stash is kept and the
// error says where it is.
func FastForward(path string, stash bool) jobs.Func {
	return func(ctx context.Context, log func(string)) error {
		var saved savedStash
		if stash {
			var err error
			if saved, err = stashAll(ctx, path, "stack orchestrator: before update", log); err != nil {
				return fmt.Errorf("stashing changes: %w", err)
			}
		}
		out, err := Git(ctx, path, "pull", "--ff-only")
		jobs.LogLines(out, log)
		if err != nil {
			if saved != "" {
				log("the update failed; changes are saved in stash " + string(saved))
			}
			return fmt.Errorf("update failed: %w", err)
		}
		if saved == "" {
			return nil
		}
		if err := saved.restore(ctx, path, log); err != nil {
			return fmt.Errorf("updated, but restoring changes failed; your changes are saved in stash %s: %w", saved, err)
		}
		saved.release(ctx, path, log)
		return nil
	}
}
