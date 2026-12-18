package workspace

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strconv"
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

// Stash is one entry of a repo's stash list, which its worktrees share.
type Stash struct {
	// Hash names the stash for DropStash; positions shift as stashes come and go.
	Hash    string `json:"hash"`
	Ref     string `json:"ref"`
	Message string `json:"message"`
	// Time is when the stash was made, in Unix seconds.
	Time int64 `json:"time"`
}

// Stashes lists a repo's stashes, newest first.
func Stashes(ctx context.Context, repoPath string) ([]Stash, error) {
	out, err := Git(ctx, repoPath, "stash", "list", "--format=%H%x1f%gd%x1f%gs%x1f%ct")
	if err != nil {
		return nil, err
	}
	list := []Stash{}
	for line := range strings.Lines(out) {
		fields := strings.SplitN(strings.TrimSuffix(line, "\n"), "\x1f", 4)
		if len(fields) < 4 {
			continue
		}
		t, _ := strconv.ParseInt(fields[3], 10, 64)
		list = append(list, Stash{Hash: fields[0], Ref: fields[1], Message: fields[2], Time: t})
	}
	return list, nil
}

// DropStash deletes the stash with the hash. Git drops a stash by position, so
// the position is looked up just before.
func DropStash(ctx context.Context, repoPath, hash string) error {
	list, err := Stashes(ctx, repoPath)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(s Stash) bool { return s.Hash == hash })
	if i < 0 {
		return fmt.Errorf("there is no stash %s", hash)
	}
	_, err = Git(ctx, repoPath, "stash", "drop", "--quiet", list[i].Ref)
	return err
}
