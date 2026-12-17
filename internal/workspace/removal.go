package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

type RemovalMode string

const (
	RemoveClean      RemovalMode = "clean"
	StashAndRemove   RemovalMode = "stash"
	DiscardAndRemove RemovalMode = "discard"
)

func (m RemovalMode) Validate() error {
	switch m {
	case RemoveClean, StashAndRemove, DiscardAndRemove:
		return nil
	default:
		return fmt.Errorf("unknown worktree removal option %q", m)
	}
}

// Removal describes local files Git would refuse to remove.
type Removal struct {
	Repo      string   `json:"repo"`
	Path      string   `json:"path"`
	Modified  []string `json:"modified"`
	Untracked []string `json:"untracked"`
	Blocked   string   `json:"blocked,omitempty"`
	CanStash  bool     `json:"canStash"`
	ReviewID  string   `json:"reviewId"`
}

func InspectRemoval(ctx context.Context, repo, path string) (Removal, error) {
	info := Removal{Repo: repo, Path: path, Modified: []string{}, Untracked: []string{}, CanStash: true}
	entry, err := os.Lstat(path)
	if err != nil {
		return info, err
	}
	if !entry.IsDir() {
		return info, errors.New("the linked worktree path must be a directory")
	}
	top, err := Git(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		return info, err
	}
	topEntry, err := os.Stat(strings.TrimSuffix(top, "\n"))
	if err != nil || !os.SameFile(entry, topEntry) {
		return info, errors.New("the path is no longer the root of a Git worktree")
	}
	changes, err := readChanges(ctx, path)
	if err != nil {
		return info, err
	}
	review := sha256.New()
	fmt.Fprintf(review, "%s\x00%s\x00", path, changes.porcelain)
	info.Modified, info.Untracked = changes.modified, changes.untracked
	info.CanStash = !changes.conflicted
	for _, name := range info.Untracked {
		// Even --untracked-files=all stops at a nested repository. Git
		// cannot stash its contents, but worktree remove --force deletes them.
		if strings.HasSuffix(name, "/") {
			info.CanStash = false
			info.Blocked = fmt.Sprintf("move the nested repository %s out of the worktree before removing it", name)
			return info, nil
		}
	}
	if len(info.Modified)+len(info.Untracked) > 0 {
		// Keep Git's protection for submodule work when proposing a stash or
		// a forced removal of the parent worktree.
		index, err := Git(ctx, path, "ls-files", "--format=%(objectmode) %(objectname)")
		if err != nil {
			return info, err
		}
		if strings.HasPrefix(index, "160000 ") || strings.Contains(index, "\n160000 ") {
			info.Blocked = "review and remove the worktree's submodules in Git first"
			return info, nil
		}
		// Status records names and flags only. Either the staged version or
		// the working copy can change independently while the review is open.
		_, _ = io.WriteString(review, index)
		if err := hashLocalFiles(ctx, review, path, slices.Concat(info.Modified, info.Untracked)); err != nil {
			return info, err
		}
	}
	info.ReviewID = fmt.Sprintf("%x", review.Sum(nil))
	lockPath, err := Git(ctx, path, "rev-parse", "--path-format=absolute", "--git-path", "locked")
	if err != nil {
		return info, err
	}
	if _, err := os.Stat(strings.TrimSuffix(lockPath, "\n")); err == nil {
		info.Blocked = "this worktree is locked; unlock it in Git before removing it"
		return info, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return info, err
	}
	if err := ProtectDetached(ctx, path); err != nil {
		info.Blocked = err.Error()
	}
	return info, nil
}

func hashLocalFiles(ctx context.Context, digest hash.Hash, path string, files []string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue // staged or unstaged deletion
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(digest, "\x00%s\x00%d:%d:", name, info.Mode(), info.Size())
		switch {
		case info.Mode().IsRegular():
			file, err := root.Open(name)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(digest, file)
			if err := errors.Join(copyErr, file.Close()); err != nil {
				return err
			}
		case info.Mode()&os.ModeSymlink != 0:
			target, err := root.Readlink(name)
			if err != nil {
				return err
			}
			_, _ = io.WriteString(digest, target)
		}
	}
	return nil
}

// ProtectDetached makes sure removing or switching a worktree preserves commits
// made on a detached HEAD.
func ProtectDetached(ctx context.Context, target string) error {
	if CurrentBranch(ctx, target) != "" {
		return nil
	}
	refs, err := Git(ctx, target, "for-each-ref", "--contains", "HEAD", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return err
	}
	if strings.TrimSpace(refs) == "" {
		return errors.New("this worktree has commits on detached HEAD; create a branch there to keep them")
	}
	return nil
}

func (r Removal) Validate(mode RemovalMode, reviewID string) error {
	if r.Blocked != "" {
		return errors.New(r.Blocked)
	}
	if mode == DiscardAndRemove && reviewID != r.ReviewID {
		return errors.New("local files changed since the review; recheck the files before discarding")
	}
	if len(r.Modified)+len(r.Untracked) == 0 {
		return nil
	}
	switch mode {
	case RemoveClean:
		return fmt.Errorf("worktree has local changes (%d modified, %d untracked)", len(r.Modified), len(r.Untracked))
	case StashAndRemove:
		if !r.CanStash {
			return errors.New("resolve the worktree's merge conflicts before stashing")
		}
	}
	return nil
}

// RemoveLinked rechecks the worktree before applying the chosen removal mode.
func RemoveLinked(ctx context.Context, repoPath, path string, mode RemovalMode, reviewID string, log func(string)) error {
	if err := mode.Validate(); err != nil {
		return err
	}
	preview, err := InspectRemoval(ctx, filepath.Base(repoPath), path)
	if err != nil {
		return err
	}
	if err := preview.Validate(mode, reviewID); err != nil {
		return err
	}
	if err := RequireLinkedWorktree(ctx, repoPath, path); err != nil {
		return err
	}
	args := []string{"worktree", "remove"}
	var saved savedStash
	if len(preview.Modified)+len(preview.Untracked) > 0 {
		switch mode {
		case StashAndRemove:
			name := fmt.Sprintf("orchestrator before removing %s (%s)", path, time.Now().Format("2006-01-02 15:04:05"))
			saved, err = stashAll(ctx, path, name, log)
			if err != nil {
				return fmt.Errorf("could not stash the worktree: %w", err)
			}
			if saved != "" {
				log("changes kept in git stash list as: " + name)
			}
		case DiscardAndRemove:
			args = append(args, "--force")
		}
	}
	out, err := Git(ctx, repoPath, append(args, "--", path)...)
	jobs.LogLines(out, log)
	if err != nil && saved != "" {
		return fmt.Errorf("worktree removal failed; changes are saved in git stash list: %w", err)
	}
	return err
}
