# Git plugin

[Install Git](../../docs/servers.md#add-a-plugin) (`git`) on the server that
owns the workspace. The **Git** tab shows branches, changes, upstream status,
stashes and recent commits across all repositories and worktrees. The plugin
uses the [core Git methods](../../docs/plugins/core-api.md#git) so it shares
the same locks as overlay operations.

## Work across repositories

- **Fetch all** refreshes remote refs for every repo with an origin.
  **Fast-forward all** updates eligible main checkouts. Use the dirty,
  behind and diverged filters to see which ones still need attention.
- **New branch set…** creates the same branch in several repos, starting
  from each default branch or a base you supply. You can immediately create
  a saved or temporary [overlay](../../docs/overlays.md). The overlay keeps
  the selection together.
- **Changes** compares each overlay branch to its default branch. **Compare
  on GitHub** shows only commits you’ve pushed.

## Update an overlay

1. **Keep up to date** previews how far each branch is behind and checks
   for conflicts. A predicted conflict in any repo blocks the whole update.
2. Choose **Rebase** to replay your commits or **Merge** to keep existing
   history. The plugin defaults to rebase. If Git still stops, the failed
   operation is undone in that repo. Earlier repos stay updated.
3. **Push** shows commits missing from each matching branch on origin.
   Review the branch names and short commit IDs. A changed list or commit
   stops the push before it starts. Pushes run one repo at a time, so a later
   failure can leave earlier repos updated. If a rebase rewrote commits
   already on origin, select **Replace what origin has** to push with a lease.

When switching away from an overlay, the plugin asks for confirmation if
any branch contains commits missing from every branch on origin. This check
also runs when you reactivate the same overlay.

## Pull requests

For GitHub repositories, **Git** lists up to 100 recently updated open pull
requests per repo with CI status. Visible views refresh every two minutes.
The server caches results for a minute and waits out GitHub rate limits.
Dashboard-only browsers hide the card unless an admin enables **Show pull
requests on the dashboard** in Web access. Titles can reveal private work.

- **Review** · In a new overlay, choose **Start from → From a pull request…**.
  Pick one per repository and review the automatically selected matches on
  branches with the same name. A fork’s pull request is fetched into
  `pr/<number>` for inspection. The plugin won’t push to the fork.
  If your local review branch has edits or the fork rewrote its history,
  rename the local branch before fetching again.
- **Publish** · Push a branch with commits beyond its base. Choose **Open
  pull request…** on the overlay and review the title, description and draft
  flag. The base defaults to the repo’s default branch.

### GitHub token

The plugin uses **GitHub token** in its server settings, falling back to the
GitHub CLI account signed in on that server. An SSH key used for Git fetches
doesn’t provide GitHub API access.

For a [fine-grained token](https://github.com/settings/personal-access-tokens/new),
select the relevant repositories and give **Pull requests**, **Checks** and
**Commit statuses** read access for the board. To [open pull requests](https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request),
give **Pull requests** write access too.

## Clean up local branches

This version of Git requires Core API 0.1.3 or later in the 0.1 series.
Update the server before installing it.

**Branch hygiene** finds merged branches, branches with a deleted upstream,
missing worktree folders and stashes older than 30 days. It skips branches
checked out anywhere. Selecting a branch marked **Unpushed commits** confirms
that you’re willing to lose those commits, including changes that may have
been squash-merged. If a branch moves while you’re reviewing it, the server
refuses the batch. Choose **Refresh** to review the current list and select
again. **Prune all** skips locked worktrees, including offline drives. Check
the repository and short hash before dropping stashes with similar names.
These actions leave origin untouched.

## Optional integrations

- With [Deploy](../../docs/automation.md#deployments), fetch first to preview
  the commits between the last rollout and the proposed ref. The Deployments
  page compares against the default branch on origin. A rollout stops before
  building if a commit is unreachable on origin, including repos with no
  origin. Exempt a stack by ID in the Git plugin settings when intentional.
- With [Agent tools](../../docs/automation.md#connect-agents), choose
  **Agent that helps** in the Git plugin settings. **Summarise** and **Write
  with an agent** run read-only. **Resolve with an agent** runs in Auto mode,
  edits conflicting worktrees one at a time and leaves pushing to you.
- The [manifest](plugin.json) defines method parameters and MCP tools.
  `git.workspace_status` and `git.overlay_changes` read state.
  `git.create_branch_set` creates branches without switching the stack.
  `git.open_pull_request` asks before publishing.
