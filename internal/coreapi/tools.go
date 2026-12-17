package coreapi

import (
	"context"
	"encoding/json"

	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/manifest"
)

// Tool is a tool offered to agents, in the shape of a plugin's mcp.tools in
// its manifest, with the core API method that runs it. Plugins read the core's
// list with tools.list.
type Tool struct {
	manifest.Tool
	// Method is the core API method the tool calls.
	Method string `json:"method"`
}

// The badges of manifest.Tool, which are the tiers the MCP server asks by.
const (
	read         = "read"
	reversible   = "reversible"
	interrupting = "interrupting"
)

// Tools returns the core MCP tools in order of increasing impact. By default
// only interrupting tools require confirmation.
func Tools() []Tool {
	return []Tool{
		tool(read, "workspace_describe", "workspace.describe", "Repos, stacks with their services and repo mapping, and existing overlays. Start here.", nil),
		tool(read, "stack_describe", "stacks.describe", "A stack's compose files, profiles, env file and services with the repos each one builds from.", stackSchema),
		tool(read, "stack_config_get", "stacks.configGet", "Read the saved stack definition for editing without running Compose. Defaults to the active stack.", stackSchema),
		tool(read, "tags_get", "tags.get", "Read tags for repos, overlays or checks. Check tags default to the active stack.", tagSchema(false)),
		tool(read, "env_requirements", "env.requirements", "Environment variables the stack's compose files reference, whether each has a default, and whether a value exists in the env file or an overlay. Names only, never values.", stackSchema),
		tool(read, "repo_dependencies", "repos.dependencies", "Services that build from a repo, the other repos those services use, so dependent branches can be found.", schema(field{"repo", "string", true}, field{"stack", "string", false})),
		tool(read, "overlay_examples", "overlays.examples", "Existing overlays with their repos, branches, pre and post steps and env names. Use them as examples.", nil),
		tool(read, "repo_status", "repos.status", "Branch, ahead and behind, changed and conflicted counts, and worktrees for one repo.", schema(field{"repo", "string", true})),
		tool(read, "repo_branches", "repos.branches", "Local and remote branches of a repo, with each local branch's upstream, ahead and behind, whether it is merged into the default branch, and the worktrees it is checked out in.", schema(field{"repo", "string", true})),
		tool(read, "repo_overview", "repos.overview", "Every repo and worktree in the workspace: branch, uncommitted changes, ahead and behind, stash count, last commit, and whether the upstream is gone.", nil),
		tool(read, "repo_compare", "repos.compare", "The commits on head that are not on base, and the files head changes since they diverged, with line counts. Base defaults to the repo's default branch.", schema(field{"repo", "string", true}, field{"head", "string", true}, field{"base", "string", false})),
		tool(read, "repo_check_merge", "repos.checkMerge", "Whether head would merge into base without conflicts, and the conflicting files if not. Changes nothing. Base defaults to the repo's default branch.", schema(field{"repo", "string", true}, field{"head", "string", true}, field{"base", "string", false})),
		tool(read, "repo_stashes", "repos.stashes", "A repo's stashes with their age, newest first.", schema(field{"repo", "string", true})),
		tool(read, "repo_commit_pushed", "repos.commitPushed", "Whether a branch on origin has a commit, as of the last fetch or push.", schema(field{"repo", "string", true}, field{"commit", "string", true})),
		tool(read, "overlay_list", "overlays.list", "Overlays, which is active, and their worktree state.", nil),
		tool(read, "overlay_preview", "overlays.preview", "What activating an overlay would rebuild, add or recreate. Changes nothing.", schema(field{"id", "string", true})),
		tool(read, "overlay_unpushed", "overlays.unpushed", "How many commits in each of an overlay's worktrees are on no branch of origin.", schema(field{"id", "string", true})),
		tool(read, "overlay_changes", "overlays.changes", "The status and diff summary of an overlay's worktree for one repo.", schema(field{"id", "string", true}, field{"repo", "string", true})),
		tool(read, "stack_status", "stacks.status", "Containers of a stack and their state. Defaults to the active stack.", stackSchema),
		tool(read, "checks_report", "checks.report", "Read the latest stack diagnostic report. Returns counts and actionable findings, with no job logs. Use all=true to include passing checks.", checksSchema),
		tool(read, "job_list", "jobs.list", "Recent jobs.", nil),
		tool(read, "job_output", "jobs.output", "The log of a job.", schema(field{"id", "string", true})),
		tool(read, "job_wait", "jobs.wait", "Wait for a job to finish, instead of polling job_list or sleeping. Returns its final status, any error and the end of its log. A wait is cut short after timeout seconds (default and most 50); if the job is still running, call job_wait again.", schema(field{"id", "string", true}, field{"timeout", "number", false})),

		tool(reversible, "repo_fetch", "repos.fetch", "Fetch origin for a repo. Does not change any checkout.", schema(field{"repo", "string", true})),
		tool(reversible, "repo_fetch_all", "repos.fetchAll", "Fetch origin for every repo in the workspace. Does not change any checkout.", nil),
		tool(reversible, "repo_fetch_pull_request", "repos.fetchPullRequest", "Fetch a GitHub pull request, including from a fork, by creating or fast-forwarding the local branch pr/<number>.", schema(field{"repo", "string", true}, field{"number", "number", true})),
		tool(reversible, "repo_checkpoint", "repos.checkpoint", "Save a restore point of a repo's uncommitted changes in its main checkout. The changes stay where they are.", schema(field{"repo", "string", true})),
		tool(reversible, "tags_set", "tags.set", "Replace the tags on one repo, overlay or check. Use slash-separated paths for sub-tags and an empty array to remove all tags.", tagSchema(true)),
		tool(reversible, "repo_create_branch", "repos.createBranch", "Create one branch in several repos, without checking it out, from each repo's default branch or from base. Creates it in all of them or in none.", branchSetSchema),
		tool(reversible, "repo_prune_worktrees", "repos.pruneWorktrees", "Remove git's records of worktrees whose folders are gone, in several repos, so their branches are free again. Worktrees that still exist are not touched.", pruneWorktreesSchema),
		tool(reversible, "checks_run", "checks.run", "Run a stack's configured diagnostics and return a compact report. If still running, use checks_report. Defaults to the active stack.", checksSchema),
		tool(reversible, "overlay_create", "overlays.create", "Create or replace an overlay with repos and branches, its pre and post steps, and env. Its worktrees are created when it is activated. If a plugin tool can link your thread to the overlay, call it next, so the overlay offers to open your thread.", overlaySchema),
		tool(reversible, "overlay_set_branch", "overlays.setBranch", "Move one repo in an overlay to another branch.", schema(field{"id", "string", true}, field{"repo", "string", true}, field{"branch", "string", true})),
		tool(reversible, "job_cancel", "jobs.cancel", "Cancel a job that an agent started.", schema(field{"id", "string", true})),
		tool(reversible, "notify", "messages.notify", "Show the user a message in the app. Tone is info, success or error.", schema(field{"message", "string", true}, field{"tone", "string", false})),
		tool(reversible, "request_review", "messages.requestReview", "Tell the user an overlay is ready for review, with a summary.", schema(field{"overlay", "string", true}, field{"summary", "string", true})),
		tool(reversible, "report_progress", "messages.reportProgress", "Leave a short note about what you are doing, for the user to read in the audit log.", schema(field{"target", "string", true}, field{"message", "string", true})),

		tool(interrupting, "workspace_set", "workspace.set", "Select the local workspace folder. Its saved stack and overlay definitions will be loaded.", schema(field{"path", "string", true})),
		tool(interrupting, "stack_select", "stacks.select", "Select an existing stack. Deactivate its current overlay before changing stacks.", schema(field{"stack", "string", true})),
		tool(interrupting, "stack_config_update", "stacks.configUpdate", "Patch the saved stack, including its service tags, local checks and Compose hook. Omitted fields are preserved. Set create=true to create a stack.", StackConfigSchema),
		tool(interrupting, "checks_fix", "checks.fix", "Apply one configured fix and recheck it. Pass the finding ID as check, the latest report's job ID as job, and the option ID as fix when there are multiple options.", checksFixSchema),
		tool(interrupting, "overlay_activate", "overlays.activate", "Make an overlay active. Its services are recreated from its worktrees.", schema(field{"id", "string", true})),
		tool(interrupting, "overlay_deactivate", "overlays.deactivate", "Stop using the active overlay. Its services are recreated from the main checkouts.", nil),
		tool(interrupting, "overlay_restore_previous", "overlays.restorePrevious", "Switch back to the overlay that was active before the last switch an agent made.", nil),
		tool(interrupting, "temporary_overlay_start", "overlays.startTemporary", "Create a temporary overlay and run the stack from it right away: repos on existing branches, with pre and post steps and env as in overlay_create. Remembers what the stack ran from. It is removed with its worktrees when it ends or when the user switches to another run. Starting one switches the user's running stack, so only do it when asked. Returns its id.", temporaryOverlaySchema),
		tool(interrupting, "temporary_overlay_end", "overlays.endTemporary", "End a temporary overlay: switch back to what the stack ran from, remove its worktrees and delete it. Ends the running one when id is left out. Refuses while a worktree has uncommitted changes, and never discards them: tell the user to end it from the Overlays tab, where they can stash or discard.", schema(field{"id", "string", false})),
		tool(interrupting, "stack_up", "stacks.up", "Start a stack. Defaults to the active stack.", stackSchema),
		tool(interrupting, "stack_down", "stacks.down", "Stop a stack. Defaults to the active stack.", stackSchema),
		tool(interrupting, "stack_build", "stacks.build", "Build a stack's images. Defaults to the active stack.", stackSchema),
		tool(interrupting, "stack_restart", "stacks.restart", "Restart one service of a stack.", schema(field{"stack", "string", false}, field{"service", "string", true})),
		tool(interrupting, "repo_update", "repos.update", "Fast-forward a repo's main checkout from upstream. Stash to set aside uncommitted changes first.", schema(field{"repo", "string", true}, field{"stash", "boolean", false})),
		tool(interrupting, "repo_update_all", "repos.updateAll", "Fast-forward the main checkout of every repo that is behind upstream and has no uncommitted changes.", nil),
		tool(interrupting, "repo_push", "repos.push", "Push a local branch to origin and track it. Pass the reviewed local commit as expectedTip. Only after a rebase, set forceWithLease to replace what origin has, which is refused if someone else pushed.", schema(field{"repo", "string", true}, field{"branch", "string", true}, field{"forceWithLease", "boolean", false}, field{"expectedTip", "string", false})),
		tool(interrupting, "overlay_sync", "overlays.sync", "Rebase or merge each of an overlay's branches onto its repo's default branch, in the overlay's worktrees. Rebase, the default, rewrites history. Changes nothing if any repo would conflict. Does not push.", syncSchema),
		tool(interrupting, "repo_delete_branches", "repos.deleteBranches", "Delete local branches. Pass each reviewed tip from repo_branches as expectedTip. Refuses the batch for a changed tip, a checked-out branch or unpushed commits without discardUnpushed.", deleteBranchesSchema),
		tool(interrupting, "repo_drop_stashes", "repos.dropStashes", "Delete stashes, named by hash as repo_stashes lists them.", dropStashesSchema),
	}
}

func tool(badge, name, method, description string, input map[string]any) Tool {
	if input == nil {
		input = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		panic(err) // the schemas are literals
	}
	askFirst := badge == interrupting
	return Tool{
		Tool:   manifest.Tool{Name: name, Description: description, Input: raw, Badge: badge, AskFirst: &askFirst},
		Method: method,
	}
}

// listTools returns the tools agents are offered by the core, for a plugin
// that offers them another way.
func (a *API) listTools(ctx context.Context) ([]Tool, error) {
	if identity.CallerFrom(ctx).PluginID() != "" {
		if err := a.RequireCapability(ctx, "tools"); err != nil {
			return nil, err
		}
	}
	return Tools(), nil
}
