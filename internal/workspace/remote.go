package workspace

import (
	"context"
	"strings"
)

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
