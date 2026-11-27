package workspace

import (
	"context"
	"strings"
)

// CheckoutPreview contains a bounded preview of local changes and commit subjects.
type CheckoutPreview struct {
	Repo          string   `json:"repo"`
	Ahead         int      `json:"ahead,omitempty"`
	AheadSubjects []string `json:"aheadSubjects,omitempty"`
	Behind        int      `json:"behind"`
	Subjects      []string `json:"subjects"`
	Changed       int      `json:"changed,omitempty"`
	Modified      []string `json:"modified,omitempty"`
	Untracked     []string `json:"untracked,omitempty"`
}

// PreviewCheckout reads Git's current status and last-fetched upstream refs.
func PreviewCheckout(ctx context.Context, status RepoStatus) *CheckoutPreview {
	if status.Error != "" || status.Ahead+status.Behind+status.Changed == 0 {
		return nil
	}
	preview := PreviewChanges(ctx, status)
	if preview == nil {
		preview = &CheckoutPreview{Repo: status.Name, Subjects: []string{}}
	}
	preview.Ahead = status.Ahead
	preview.Behind = status.Behind
	if status.Ahead > 0 {
		preview.AheadSubjects = commitSubjects(ctx, status.Path, "@{upstream}..HEAD")
	}
	if status.Behind > 0 {
		preview.Subjects = commitSubjects(ctx, status.Path, "HEAD..@{upstream}")
	}
	return preview
}

// PreviewChanges lists tracked and untracked paths for the specified checkout.
func PreviewChanges(ctx context.Context, status RepoStatus) *CheckoutPreview {
	if status.Error != "" || status.Changed == 0 {
		return nil
	}
	preview := &CheckoutPreview{Repo: status.Name, Changed: status.Changed, Subjects: []string{}}
	if changes, err := readChanges(ctx, status.Path); err == nil {
		modified, untracked := changes.modified, changes.untracked
		preview.Changed = len(modified) + len(untracked)
		preview.Modified = modified[:min(len(modified), 8)]
		preview.Untracked = untracked[:min(len(untracked), 8)]
	}
	return preview
}

func commitSubjects(ctx context.Context, path, comparison string) []string {
	if out, err := Git(ctx, path, "log", "-n", "3", "--format=%s", comparison, "--"); err == nil {
		if subjects := strings.TrimSpace(out); subjects != "" {
			return strings.Split(subjects, "\n")
		}
	}
	return []string{}
}
