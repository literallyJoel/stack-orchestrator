# Stack Orchestrator

A desktop app for macOS and Linux for running a compose stack alongside git worktrees of the repositories it is built from.

## Local server

The desktop app starts a background server on the same computer by default. The server owns the workspace, Docker Compose operations, and jobs. It keeps running when the desktop app quits and the app reconnects when reopened.

To build the standalone server:

```sh
CGO_ENABLED=0 go build -o bin/stack-orchestrator-server ./cmd/stack-orchestrator-server
```

## Features

- **Settings.** Choose a workspace folder, and add stacks by picking their compose files. Each stack maps its services to the repos they run code from. Compose profiles are detected from the files and switched on per stack.
- **Stack.** The base stack, always run from your main checkouts. Start, build and stop it, with per-service restart and logs. When an overlay is active, the stack runs with its worktrees instead.
- **Overlays.** A named set of repo branches laid over the base stack. Each repo's branch lives in its own worktree. Activating an overlay points the services mapped to its repos at those worktrees and rebuilds only those services. Where a compose file sits in one of those repos, the overlay runs that file from its worktree, so compose changes on the branch apply, including new containers. Compose reads `.env` from the main checkout, as the base stack does. Optional pre and post steps run in each repo's worktree: a file in the repo runs as a script, anything else runs as a shell command, so `vpr build` works without a file. Deactivating restores the base configuration and removes containers only the overlay defined.
- **Repos.** Branch, upstream position and uncommitted changes for every repo in the workspace.
- **Jobs.** Long-running operations run as jobs with live output and cancellation.

### Tags

In **Stack**, select a service and choose **Add tags** or **Edit tags** in its details. Pick from the existing tags or type a new one. You can also edit tags in **Settings → Stacks → Edit** under **Service repos and tags**. Use a slash for sub-tags, such as `Platform/Database`. In **Stack → Filter services**, selecting `Platform` includes its sub-tags. Selecting several tags shows services that match all of them.

Overlays and Repos offer the same tag controls in their details panes. Tagged items appear in collapsible sections, with sub-tags nested under their parent and Untagged at the end. An item appears under each of its tags. Pin a section to move it above its siblings. Repo and overlay tags are saved per workspace, and service tags are scoped to a stack.

In **Repos**, **Stash & update** reapplies staged, unstaged, and untracked changes to the updated checkout. If the repository has other stashes, the job keeps its restore point and logs its Git object ID. Linked worktrees share the same stash list.

In a service's details, **Check for updates** fetches remote refs for its configured repos. **Update** fast-forwards its checkouts and leaves the container running so hot reload can pick up the changes. Choose **Update and restart** from the arrow beside **Update** when the service needs a restart. Both actions use the active overlay's worktrees for the repos it supplies.
In Stack and Repos, hover over a checkout's status for commit subjects ahead of or behind the last-fetched upstream, or for a file list when local changes are present. Hover over **Update** to preview the incoming commits.
In Overlays, hover over a changes badge to see the affected files in the overlay worktrees.

### Default branches in overlays

Select the repository's default branch in the overlay branch picker even when the canonical checkout is already using it. The overlay gets a separate Git worktree pinned to the current local branch tip, or the origin tip if the branch exists only on origin. The orchestrator uses `origin/HEAD` to identify the default branch and recognises `main` and `master` when that ref is absent.

Use **Switch branch → Refresh snapshot** to move that worktree to the current tip. Git checks for conflicting local edits. If you commit in the snapshot, create a branch at that commit before switching away or removing the worktree.

### Compose hooks

Set **Compose hook** on a stack to let a local command supply extra Compose files, interpolation variables, or credential commands. The hook runs from the first Compose file's directory during inspection and stack operations. Use the Compose file picker for static overrides and a hook when the file list or settings need to be generated.

The hook receives one JSON object on stdin with `workspace`, `project`, `files`, and `profiles`. For overlays it also receives `overlay`, `worktrees`, and `branches`. The last two map repo names to checkout paths and selected branch names. A generator can use those paths for local project discovery and write its Compose file outside the repos, with separate outputs for the base stack and each overlay.

The hook writes one JSON object to stdout. Every field is optional. For example, a hook can return:

```json
{
  "files": ["/absolute/path/to/local-projects.compose.json"],
  "environment": {"LOCAL_MODE": "1"},
  "secretCommands": {"GH_TOKEN": ["gh", "auth", "token"]}
}
```

Extra files are appended in order, before the orchestrator's overlay override. Relative paths are resolved from the hook's working directory. Overlay variables take precedence over hook environment variables.

Each credential command runs directly from its argument list when Compose needs to start or build containers, including overlay recreation. It must return one non-empty line on stdout. The app passes the result to Compose in memory and redacts it from that operation's output. The Compose file decides where to use it, for example via a build secret or a selected service's `GH_TOKEN` environment entry. Use an optional substitution such as `${GH_TOKEN:-}` so Compose can inspect the configuration without running the credential command. Use `profiles` in the hook to return credentials only for the enabled integrations that need them.

## Requirements

- macOS or Linux, with `git` and Docker (including the `docker compose` plugin) installed.
- Visual Studio Code, for the editor shortcut. On Linux, its `code` command must be on your PATH.
- On Linux, GTK 4 and WebKitGTK 6.0 (`libgtk-4-1` and `libwebkitgtk-6.0-4` on Debian and Ubuntu; `gtk4` and `webkitgtk6.0` on Fedora). Building also needs their development packages (`libgtk-4-dev` and `libwebkitgtk-6.0-dev` on Debian and Ubuntu).

## Development

Build the desktop app with Go and the Wails 3.1 CLI. If you install the CLI with `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`, put the resulting `wails3` binary on your PATH as `wails` for this project's tasks.

Run the app with hot reload:

```sh
wails dev -config ./build/config.yml
```

The Vite dev server listens on `127.0.0.1:9245`. Stop any stale server on that port before starting.

### Local checks

From the repository root, install dependencies on a fresh checkout or after a
lockfile change. Run `wails task check` again any time without reinstalling.

```sh
npm --prefix frontend ci
wails task check
```

The desktop app embeds `frontend/dist`, so the check builds the frontend before
running Go tests. For a shorter feedback loop, build once with `npm --prefix frontend run build`,
then run a focused suite such as `go test ./internal/workspace` or
`npm --prefix frontend test -- ReposPanel`. Go tests use temporary repositories.

After changing an exposed Go method, type or event, run
`wails task common:generate:bindings`. It updates the service proxies, Wails
bindings. `wails dev` also runs this task.

### Building the app

Build the app and install it as `/Applications/Stack Orchestrator.app`:

```sh
wails task install
```

On Linux, `wails task build` builds `bin/stack-orchestrator`, and `wails task package` builds an AppImage and `.deb`, `.rpm` and Arch packages.

The installed app and `wails dev` share their settings in `~/Library/Application Support/StackOrchestrator` on macOS, and `~/.config/StackOrchestrator` on Linux (or under `$XDG_CONFIG_HOME` when it is set). `wails task build:server` builds the standalone daemon without GTK, WebKit, Node, or frontend assets.

`wails task release:mac VERSION=0.2.0` builds a universal (Apple silicon and Intel) app in `bin/release`. Pushing a tag such as `v0.2.0` runs `.github/workflows/release.yml`, which builds it, signs and notarizes it when the Apple secrets listed in that file are set, and attaches a zip to the GitHub release. Without those secrets the app is only ad-hoc signed, and people opening a download have to allow it once in System Settings > Privacy & Security.

The icon's source is `build/appicon.png` and the Icon Composer file `build/appicon.icon`. After changing either, regenerate the platform icons with `wails task common:generate:icons`.

### Components

The UI uses [shadcn/ui](https://ui.shadcn.com) components in the `base-mira` style, configured in `frontend/components.json`. Add a component with:

```sh
cd frontend
npx shadcn@4.23.0 add <name>
```

## Layout

- `main.go` embeds the frontend and starts the desktop app or server.
- `internal/server` and `cmd/stack-orchestrator-server`: the workspace services and standalone daemon.
- `internal/desktop` owns the Wails window, server connection, UI events and generated service proxies.
- `internal/rpc` defines the protocol between the desktop app and the server.
- `internal/config`: workspace pointer, settings and stack definitions.
- `internal/compose`: runs Docker Compose for a project, including the resolved configuration used to build overlays.
- `internal/overlay`: overlays: their worktrees and on-disk layout, the compose override, activation, preview and steps.
- `internal/workspace`: repos in the workspace: discovery, git status, branches, worktrees, fetching and updating.
- `internal/mapping`: suggests the repo a compose service runs its code from.
- `internal/jobs`: background jobs with output buffering and cancellation.
- `internal/sysenv`: finds and runs external tools with a PATH that works when the app starts from Finder or a desktop launcher.
- `internal/editor`, `internal/store`, `internal/slug`: small shared helpers.
- `frontend/src`: React interface. `lib/` holds the API layer and hooks; `components/` holds the panels.
