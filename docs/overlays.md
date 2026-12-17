# Working with overlays

An overlay selects one branch per repository for the **active stack**.
One overlay runs at a time. The Compose project stays the same, so a local
proxy can keep serving the same development URL. **Main checkouts** means
the original folders in your workspace, whatever branch each has checked out.

![The gift-cards overlay maps three services to worktrees in orders-api, storefront and payments. The storefront has two changed files.](images/overlays.png)

## Review a change across repositories

1. In **Overlays → New overlay**, name the change and select the repositories
   and branches. Choose **Create overlay**. If the [Git plugin](../plugins/git/README.md#pull-requests)
   is enabled, **Start from** also lets you pick pull requests.
2. Choose **Activate** and check the preview. After the job finishes, **Stack**
   shows the branch behind each checkout and marks the affected services.
3. Switch back with **Use main checkouts**. A saved overlay keeps its worktrees,
   including edits. **Running from → Back to…** returns to the previous selection.

For a one-off review, use **Running from → New temporary overlay…**. Pick an
existing branch and use **Add another repo** as needed. **End temporary
overlay** restores the previous selection and removes the temporary worktrees.
Git branches remain. If you’ve made changes, choose **Keep as overlay** to
continue later. Switching away automatically cleans up only clean temporary
worktrees. You can finish the others from **Overlays**.

### Share with a teammate

Push every branch the reviewer needs. **Share… → Copy** copies branch names
and repository origins. Check origins for local paths or personal SSH logins
before sharing. Uncommitted edits and overlay environment values stay on
your machine. If a branch moves, the recipient may see a different commit.
Include steps only if the reviewer needs them.

On the receiving side, choose **Overlays → Import…**, paste the text and
choose **Review**. Check each match. SSH and HTTPS origins can match even
when folder names differ. If either origin is missing, the app falls back to
the folder name. An admin can **Clone** missing repositories using the
connected server’s Git credentials.

Review any commands before selecting **Keep these steps**. **Add** fetches
missing branches and saves the overlay. **Add and apply** also switches the
active stack. Each teammate still needs their own stack mappings.

To share the broader setup, use **Settings → Workspace → Export settings**.
The JSON includes relative Compose paths, profiles, service mappings, saved
branches, check names and tags. It omits external paths, temporary overlays,
environment values and local preferences. **Include workspace automation**
adds hooks, steps, checks and fixes. Look for embedded secrets and personal
paths before sharing it.

## Decide where to keep your edits

| Goal | Action | Effect |
| --- | --- | --- |
| Free your usual folders for another task | **Stack → Running from → Park in overlay** | Moves selected branches and staged, unstaged and untracked changes to worktrees. The main checkouts switch to their default branches. |
| Run your own code again | **Use main checkouts** | Restores the base configuration and removes containers defined only by the overlay. Saved worktrees stay on disk. |
| Continue an overlay in your usual folders | **Bring into main** | Checks out the overlay branches in clean main checkouts, carries their edits across and removes the overlay and its worktrees. This doesn’t merge branches. |
| Recover worktrees without a saved overlay | **Overlays → Orphaned → Adopt overlay** | Restores the saved record if available. Otherwise, reconstructs the branch list from the worktrees. |

Use **Switch branch** to change a running checkout. To add or remove repos,
deactivate the overlay first. Branch edits saved in **Edit** take effect on
the next activation. Commit or stash changes in a worktree before switching
it to a different branch.

Selecting the default branch in an overlay creates a **snapshot** at its
current tip. Use **Switch branch → Refresh snapshot** to pick up later commits.
If you commit inside a snapshot, create a branch there before switching away
or removing the worktree so the commit stays reachable.

## Find a checkout

Hover over a checkout’s status to see changed files or incoming commits.
**Repos → Stash & update** reapplies staged, unstaged and untracked changes
after updating. Worktrees of the same repo share the stash list.

Use tags to group related work across **Stack**, **Checks**, **Repos** and
**Overlays**. A tag such as `Platform/Database` also matches the `Platform`
service filter. Selecting several tags shows services matching all of them.
Service and check tags belong to a stack. Repo and overlay tags belong to
the workspace.

## When a service runs the wrong code

- **Check the mapping.** In **Settings → Workspace → Edit**, map each service
  to every repository it uses. If both `api` and `worker` build from
  `orders-api`, map both. The app redirects build contexts and bind mounts
  pointing inside that repository. A prebuilt image alone has no local code
  to redirect.
- **Check the files.** Compose files inside an overlaid repository come from
  its worktree. If a later Compose file moves into a worktree, the first must
  move too because Compose resolves relative paths from it. The main
  checkout’s `.env` still supplies interpolation values.
- **Check the worktree.** New worktrees copy ignored local files such as
  certificates, skipping `node_modules`. Use a pre-step to install dependencies.
  Files in an existing worktree can differ from your main checkout.
- **Check what changed upstream.** **Check for updates** fetches refs.
  **Update** fast-forwards the service’s checkouts and leaves the container
  running for hot reload. Choose **Update and restart** if needed. With an
  overlay active, these actions target its worktrees where applicable.

See [steps and Compose hooks](automation.md#steps-checks-and-hooks) for commands
that need to run as part of setup.
