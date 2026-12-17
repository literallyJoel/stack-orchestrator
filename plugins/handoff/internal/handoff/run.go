package handoff

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const rules = `Rules for this handoff:
- Do not push. Do not run git push, and do not create or update pull requests or remote branches.
- Do not change git remotes.
- Only commit when the task asks you to. Otherwise leave changes in the working tree.
- When you finish, summarise what you changed and anything left undone.`

func message(prompt string) string {
	return strings.TrimRight(prompt, "\n") + "\n\n" + rules
}

type attempt struct {
	label string
	// Only confirmed failures may be retried against the same checkout.
	run func(ctx context.Context, log func(string), message string) error
}

// errStopped means the user interrupted or cancelled a run, so no backup is
// tried.
var errStopped = errors.New("stopped by the user")

type unconfirmedRun struct{ error }

func (e unconfirmedRun) Unwrap() error { return e.error }

// run tries each attempt in order until one finishes. Each attempt after a
// failure is told about it, because the earlier agent may have changed the repo
// before it stopped.
func run(ctx context.Context, log func(string), prompt string, attempts []attempt) error {
	var failed []string
	for i, a := range attempts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 {
			log("Trying the backup " + a.label + ".")
		}
		p := prompt
		if len(failed) > 0 {
			p = retryNote(failed) + prompt
		}
		err := a.run(ctx, log, message(p))
		var unknown unconfirmedRun
		switch {
		case err == nil:
			return nil
		case errors.As(err, &unknown):
			log(a.label + ": " + err.Error())
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errStopped):
			log(a.label + " was " + err.Error() + ". Not trying a backup.")
			return nil
		}
		log(a.label + " did not finish: " + err.Error())
		failed = append(failed, a.label)
	}
	if len(failed) == 0 {
		return errors.New("there is nothing to run the handoff on")
	}
	return fmt.Errorf("every attempt failed: %s", strings.Join(failed, ", "))
}

func retryNote(failed []string) string {
	return fmt.Sprintf("An earlier attempt with %s stopped before finishing. Before doing anything, check the repository's current state (git status, git log) so you do not repeat finished work or undo partial changes.\n\n", strings.Join(failed, ", "))
}
