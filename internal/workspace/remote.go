package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/fspath"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// OriginURLs reads the origin of each repo, a few at a time. Each name has
// an entry, including repos without a remote.
func OriginURLs(ctx context.Context, repos []Repo) map[string]string {
	urls := make([]string, len(repos))
	ReadRepos(len(repos), func(i int) { urls[i] = OriginURL(ctx, repos[i].Path) })
	byName := make(map[string]string, len(repos))
	for i, r := range repos {
		byName[r.Name] = urls[i]
	}
	return byName
}

// RemoteKey reduces a remote URL to its host and path, in lower case, without
// a scheme, user, port or trailing .git. Hosts serve a repo over SSH and HTTPS
// under the same path, so both forms reduce to the same key.
func RemoteKey(raw string) string {
	s := strings.TrimSpace(raw)
	if u, err := url.Parse(s); err == nil && u.Scheme != "" && u.Opaque == "" {
		s = u.Hostname() + "/" + u.Path
	} else if host, repoPath, ok := strings.Cut(s, ":"); ok && !strings.Contains(host, "/") {
		// The scp-like form, [user@]host:path, which is not a URL to Go.
		s = host[strings.LastIndex(host, "@")+1:] + "/" + repoPath
	}
	if s == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(path.Clean(s), ".git"))
}

// CloneFolder is the folder a clone of a remote URL goes in: the repository's
// name, as git clone would pick it.
func CloneFolder(remote string) (string, error) {
	name := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(remote), "/"), ".git")
	name = name[strings.LastIndexAny(name, "/:")+1:]
	if err := fspath.ValidateComponent(name); err != nil {
		return "", fmt.Errorf("can't tell which folder to clone %s into: %w", remote, err)
	}
	return name, nil
}

// checkRemote refuses a URL git would read as an option, or one with spaces or
// control characters, which no shared remote has.
func checkRemote(remote string) error {
	if remote == "" || strings.HasPrefix(remote, "-") || strings.ContainsFunc(remote, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return fmt.Errorf("%q is not a repository URL", remote)
	}
	return nil
}

// RemoteHasBranch asks a remote whether it has branch, which also shows that
// git can reach it with the credentials it has. The error says why not.
func RemoteHasBranch(ctx context.Context, remote, branch string) (bool, error) {
	if err := checkRemote(remote); err != nil {
		return false, err
	}
	out, err := Git(ctx, os.TempDir(), "ls-remote", "--heads", "--end-of-options", remote, "refs/heads/"+branch)
	return strings.TrimSpace(out) != "", err
}

// BranchSource says where a repo has branch: "local" for a local branch,
// "origin" when only origin's copy has been fetched, or "" when it has neither.
func BranchSource(ctx context.Context, repoPath, branch string) string {
	switch ref := branchRef(ctx, repoPath, branch); {
	case strings.HasPrefix(ref, "refs/heads/"):
		return "local"
	case ref != "":
		return "origin"
	}
	return ""
}

// CheckCloneDestination uses Lstat because even a dangling symlink occupies
// the name. Only a missing path can be offered for cloning.
func CheckCloneDestination(root, name string) error {
	if err := fspath.ValidateComponent(name); err != nil {
		return err
	}
	_, err := os.Lstat(RepoPath(root, name))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("cannot check clone destination %s: %w", name, err)
	default:
		return fmt.Errorf("the workspace already has a folder called %s", name)
	}
}

// Clone clones remote into the folder name under root, as a job, with the
// credentials git has. The folder must not exist yet.
func Clone(root, remote, name string) (jobs.Func, error) {
	if err := checkRemote(remote); err != nil {
		return nil, err
	}
	if err := CheckCloneDestination(root, name); err != nil {
		return nil, err
	}
	clone := GitJob(root, "clone", "--end-of-options", remote, name)
	return func(ctx context.Context, log func(string)) error {
		if err := clone(ctx, log); err != nil {
			return fmt.Errorf("could not clone %s. Check that git can reach it with your credentials: %w", remote, err)
		}
		return nil
	}, nil
}
