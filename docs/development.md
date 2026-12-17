# Developing Stack Orchestrator

Run commands from the repository root. For a server-only change, go straight
to [Build the server](#build-the-server). To extend the app, try the
[Hello plugin](plugins/README.md) first.

## Build the desktop app

Use Git, the Go toolchain in [go.mod](../go.mod), Node.js 24 and npm 11.10
or newer. The frontend and plugin UIs share a root lockfile. The
[project npm settings](../.npmrc) set a seven-day minimum release age.

- On Ubuntu 24.04, run `bash build/install-desktop-deps.sh` to install the
  GTK 4 and WebKitGTK 6.0 development packages using `sudo apt-get`.
- On macOS, install Xcode Command Line Tools with `xcode-select --install`.

Install the Wails CLI version the app uses. The build tasks expect it on
`PATH` as `wails`. These commands keep it in the checkout’s ignored `bin/`
directory, so repeat the `export` in a fresh shell.

```sh
mkdir -p bin/tools
export PATH="$PWD/bin/tools:$PATH"
wails_version=$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)
GOBIN="$PWD/bin/tools" go install "github.com/wailsapp/wails/v3/cmd/wails3@$wails_version"
ln -sf wails3 bin/tools/wails
npm ci
wails task build
```

Development builds share state with the installed app by default.
[Isolate a run](#isolate-a-run) to try changes with a fresh workspace.
Launch `./bin/stack-orchestrator` or run `wails task dev` for hot reload.
Vite listens on `127.0.0.1:9245`. If the port is busy, check for a previous
dev process.

`wails task package` creates a macOS app bundle or Linux packages. On macOS,
`wails task install` **replaces** `/Applications/Stack Orchestrator.app`.

## Build the server

Only Go is needed. Use `GOOS=linux GOARCH=arm64` alongside `CGO_ENABLED=0`
to cross-compile for a Linux ARM host.

```sh
CGO_ENABLED=0 go build -o bin/stack-orchestrator-server ./cmd/stack-orchestrator-server
./bin/stack-orchestrator-server version
```

With Wails installed, `wails task build:server` builds the same target.
The desktop binary also accepts `server` as its first argument, so
`./bin/stack-orchestrator server status` checks its local daemon.
See [server setup](servers.md) and [CLI calls](automation.md#command-line).

## Isolate a run

The desktop and server share an app directory. Use a short temporary path
so the Unix socket fits, and keep the same environment in shells that need to
talk to this instance.

```sh
export STACK_ORCHESTRATOR_DIR="$(mktemp -d)"
wails task dev
```

The app directory holds the workspace pointer (`workspace.json`), plugin
installs, `server.sock` and `server.log`. The default is
`~/Library/Application Support/StackOrchestrator` on macOS and
`${XDG_CONFIG_HOME:-$HOME/.config}/StackOrchestrator` on Linux.

**Choose a disposable workspace and Compose project for integration tests.**
The workspace still owns `.orchestrator/settings.json` and
`.worktrees/<overlay>/<repo>`. Docker, Git credentials and the system
keychain are shared. Close the installed app when testing the desktop MCP
relay so only one app handles the connection.

If a Go change seems to have no effect, check `server status`. The daemon
survives closing the window. After jobs finish, quit the client and run
`./bin/stack-orchestrator server stop` with the same app directory. Reopening
the client starts a fresh server. Use `server serve` to observe it in the
foreground.

## Trace a change

[The root command](../main.go) embeds the frontend and selects server or
desktop mode. [The desktop package](../internal/desktop) owns the Wails
window, native services, transports and local plugin host. You can test it
with `go test ./internal/desktop` before building the frontend.

For a stack operation, follow **Stack → Start** from the button to Compose.

1. [StackPanel](../frontend/src/components/StackPanel.tsx) calls the
   [frontend API](../frontend/src/lib/api.ts). Keep native capabilities
   behind [host](../frontend/src/lib/host.ts) so the same UI works in a browser.
2. Desktop bindings call generated Go proxies over the
   [selected connection](../internal/desktop/connection.go). The [web build](../frontend/vite.config.ts)
   substitutes [browser services](../frontend/src/web/services) that send
   JSON-RPC over [one WebSocket](../frontend/src/web/rpc.ts).
3. [The server](../internal/server/server.go) registers services.
   [StackService](../internal/server/services_stack.go) selects the running
   configuration and starts jobs. Enforce permissions in the
   [server policy](../internal/server/roles.go). Browser dashboard access
   also has a [restricted set of calls](../internal/webaccess).
4. [Compose](../internal/compose) runs the project. [Overlay](../internal/overlay)
   builds the overrides from [repository worktrees](../internal/workspace).
   [Job reservations](../internal/server/overlay_switch.go) keep the selected
   checkouts stable until the job finishes. A reservation must outlive the
   RPC that started the job.

After changing an exposed Go method, type or event, run
`wails task common:generate:bindings`. Review and commit the changes to
`internal/desktop/proxies_gen.go`, `frontend/bindings/` and `frontend/src/web/services/`.
For a change to the browser app embedded in Web access, run
`bash plugins/web/prepare.sh` before building that plugin’s Go binary.
[Plugin packaging](plugins/README.md#run-hello) does this automatically.

## Change the UI

Start with the [shared components](../frontend/src/components/ui) and
[theme variables](../frontend/src/styles.css). The
[shadcn configuration](../frontend/components.json) belongs to the frontend
workspace. Plugins import UI through the [host SDK](plugins/ui-sdk.md#loading).
Code shared only between plugins lives in [plugins/ui](../plugins/ui).

If you edit `build/appicon.png` or `build/appicon.icon`, run
`wails task common:generate:icons` to refresh the platform icons.

## Check a change

Run `npm ci` after a lockfile change. **`wails task check`** runs Vitest in
both modes, type-checks and builds both frontends, builds plugin UIs, then
runs `go test -race -vet=all ./...`. The desktop binary embeds
`frontend/dist`, so build the frontend once before running the full Go suite
on its own.

Go tests use [Ginkgo v2](https://onsi.github.io/ginkgo/) and
[Gomega](https://onsi.github.io/gomega/). Each package has one
`suite_test.go`. Add specs beside the code under test. Use `SpecContext` for
cancellable work and `DeferCleanup` for resources created by a spec.
`go test` runs the suites directly. To select individual specs, pass
`-ginkgo.focus` after `-args`. The `docker` label selects tests that start
real containers. They skip when Docker is unavailable.

Run Vitest from the frontend workspace for both app and plugin UI tests.
The web run uses the browser service bindings.

```sh
go test ./internal/overlay ./internal/server
go test -v ./internal/overlay -args -ginkgo.focus='Moving work between checkouts'
go test -v ./internal/compose ./internal/server -args -ginkgo.label-filter=docker
npm test -w frontend -- ReposPanel
npm run test:web -w frontend
npm run build -w plugins/git
```

[CI](../.github/workflows/ci.yml) also checks Go formatting, `go mod tidy -diff`
and runs `gosec ./...` on Linux. See [plugin contract checks](plugins/README.md#change-a-contract)
for API changes and [releases](releases.md) for versioning and packaging.

## Keep release notes separate

Release Please assigns each commit to every package it touches. CI checks
release messages against the [configured paths](../release-please-config.json).
The app includes root files such as `package-lock.json`, so put shared
lockfile updates in a separate `chore` commit when needed.

One PR can change several components. Use a plain title such as
“Show deployment progress on the dashboard” because GitHub includes it in
the merge message. Give each component its own commit, for example
`feat(deploy): report rollout progress` and `feat(web): show rollout progress`.
Choose **Create a merge commit** or **Rebase and merge** to preserve those
boundaries. Squashing combines the changes again.

Run the same check locally with `node build/check-release-commits.mjs origin/main`.
Append `HEAD "Your PR title"` to check the proposed title too.
