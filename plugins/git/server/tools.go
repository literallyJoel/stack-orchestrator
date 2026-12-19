package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// tools are the plugin's MCP tools (plugin.json, mcp.tools), by name, which
// main serves. Their tiers are the manifest's: reading is `read`, creating
// local branches `reversible`, and opening a pull request, which others see,
// `interrupting`. Tools that push, rewrite history or delete are the core's
// (repo_push, overlay_sync, repo_delete_branches), which ask first.
func (s *Service) tools() map[string]any {
	return map[string]any{
		"git.workspace_status":  s.workspaceStatus,
		"git.create_branch_set": s.createBranchSetTool,
		"git.overlay_changes":   s.overlayChanges,
		"git.open_pull_request": s.OpenPullRequest,
	}
}

type noInput struct{}

func (s *Service) workspaceStatus(ctx context.Context, _ noInput) (json.RawMessage, error) {
	return s.Overview(ctx)
}

// branchSetInput is the input of git.create_branch_set. It has no start, so
// the tool never switches the user's running stack, which is another tier.
type branchSetInput struct {
	Branch string   `json:"branch"`
	Repos  []string `json:"repos"`
	Base   string   `json:"base,omitempty"`
}

func (s *Service) createBranchSetTool(ctx context.Context, in branchSetInput) (string, error) {
	if _, err := s.CreateBranchSet(ctx, BranchSet{Branch: in.Branch, Repos: in.Repos, Base: in.Base}); err != nil {
		return "", err
	}
	return fmt.Sprintf("Created %s in %s.", in.Branch, strings.Join(in.Repos, ", ")), nil
}

type overlayInput struct {
	Overlay string `json:"overlay"`
}

func (s *Service) overlayChanges(ctx context.Context, in overlayInput) ([]RepoChanges, error) {
	return s.Changes(ctx, in.Overlay)
}
