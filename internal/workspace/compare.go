package workspace

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Commit is one commit, as history lists show it.
type Commit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	// Time is the commit time, in Unix seconds.
	Time int64 `json:"time"`
}

// commitFormat is the git log format parseCommit reads.
const commitFormat = "--format=%H%x1f%s%x1f%an%x1f%ct"

func parseCommit(line string) Commit {
	fields := strings.SplitN(strings.TrimSuffix(line, "\n"), "\x1f", 4)
	if len(fields) < 4 {
		return Commit{}
	}
	t, _ := strconv.ParseInt(fields[3], 10, 64)
	return Commit{Hash: fields[0], Subject: fields[1], Author: fields[2], Time: t}
}

// LastCommit returns the commit checked out at dir.
func LastCommit(ctx context.Context, dir string) (Commit, error) {
	out, err := Git(ctx, dir, "log", "-1", commitFormat)
	if err != nil {
		return Commit{}, err
	}
	return parseCommit(out), nil
}

// maxCompareCommits bounds the commits a comparison lists. TotalCommits still
// counts them all.
const maxCompareCommits = 200

// Comparison is what head has that base does not: its commits, and the files
// it changes since the two diverged.
type Comparison struct {
	Base string `json:"base"`
	Head string `json:"head"`
	// Commits are newest first, at most maxCompareCommits of them.
	Commits      []Commit     `json:"commits"`
	TotalCommits int          `json:"totalCommits"`
	Files        []FileChange `json:"files"`
	Insertions   int          `json:"insertions"`
	Deletions    int          `json:"deletions"`
}

// FileChange is one file a comparison changes. A binary file counts no lines.
type FileChange struct {
	Path string `json:"path"`
	// OldPath is the path before a rename, or "".
	OldPath    string `json:"oldPath,omitempty"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	Binary     bool   `json:"binary,omitempty"`
}

// Compare lists the commits on head that are not on base, and the files head
// changes since its merge base with base, as a pull request from head into
// base would show them.
func Compare(ctx context.Context, repoPath, base, head string) (Comparison, error) {
	c := Comparison{Base: base, Head: head, Commits: []Commit{}, Files: []FileChange{}}
	span := base + ".." + head
	count, err := Git(ctx, repoPath, "rev-list", "--count", "--end-of-options", span)
	if err != nil {
		return Comparison{}, err
	}
	c.TotalCommits, _ = strconv.Atoi(strings.TrimSpace(count))
	log, err := Git(ctx, repoPath, "log", commitFormat, "-n", strconv.Itoa(maxCompareCommits), "--end-of-options", span)
	if err != nil {
		return Comparison{}, err
	}
	for line := range strings.Lines(log) {
		c.Commits = append(c.Commits, parseCommit(line))
	}
	diff, err := Git(ctx, repoPath, "diff", "--numstat", "-z", "-M", "--end-of-options", base+"..."+head)
	if err != nil {
		return Comparison{}, err
	}
	// Each entry is "added\tdeleted\tpath", or for a rename
	// "added\tdeleted\t" followed by the old and new paths, NUL-separated.
	fields := strings.Split(diff, "\x00")
	for i := 0; i < len(fields); i++ {
		counts := strings.SplitN(fields[i], "\t", 3)
		if len(counts) < 3 {
			continue
		}
		f := FileChange{Path: counts[2]}
		if f.Path == "" && i+2 < len(fields) {
			f.OldPath, f.Path = fields[i+1], fields[i+2]
			i += 2
		}
		if counts[0] == "-" {
			f.Binary = true
		} else {
			f.Insertions, _ = strconv.Atoi(counts[0])
			f.Deletions, _ = strconv.Atoi(counts[1])
		}
		c.Insertions += f.Insertions
		c.Deletions += f.Deletions
		c.Files = append(c.Files, f)
	}
	return c, nil
}

// MergeConflicts returns the files that would conflict when head and base are
// merged, or none when they merge cleanly. It changes nothing: git merges the
// trees in memory and writes only objects nothing refers to.
func MergeConflicts(ctx context.Context, repoPath, base, head string) ([]string, error) {
	out, err := Git(ctx, repoPath, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", "--end-of-options", base, head)
	// The output is the merged tree, then the conflicted files, NUL-terminated.
	// Git exits 1 for a conflicted merge, so only a failure without conflicts
	// is an error.
	files := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")[1:]
	if err != nil && len(files) == 0 {
		return nil, fmt.Errorf("could not check %s against %s: %w", head, base, err)
	}
	return files, nil
}

// CommitPushed reports whether a branch of origin has the commit, as of the
// last fetch or push.
func CommitPushed(ctx context.Context, repoPath, rev string) (bool, error) {
	commit, err := resolveCommit(ctx, repoPath, rev)
	if err != nil {
		return false, err
	}
	out, err := Git(ctx, repoPath, "for-each-ref", "--count=1", "--format=%(refname)", "--contains="+commit, "refs/remotes/origin")
	return strings.TrimSpace(out) != "", err
}
