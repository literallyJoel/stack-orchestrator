# Writing a plugin

Start with [Hello](../../plugins/hello). It has a server method, an MCP
tool, an overlay badge and a desktop method. Most plugins need only a
subset of these.

- Put work that needs the workspace, Git or Docker in the **server** part.
  [Hello’s server](../../plugins/hello/server/main.go) registers `hello.Greet` and
  reuses it for the `hello.greet` tool. [The Go SDK](../../pkg/pluginsdk)
  handles the handshake, requests, settings and events.
- Put work that needs the user’s computer, such as an SSH connection, in
  the **desktop** part. [Hello’s desktop](../../plugins/hello/desktop/main.go)
  has its own settings and lifetime. It can run before a server connects.
- For a **UI**, declare the slot and component in
  [plugin.json](../../plugins/hello/plugin.json). The
  [badge](../../plugins/hello/ui/src/Badge.jsx) uses the host’s React and
  [UI SDK](ui-sdk.md). Change the implementation and the declaration together.

## Run Hello

From the repository root, use the [server build](../development.md#build-the-server)
and the same packaging script as CI. You’ll need Node.js, npm, Bash, `jq`,
Python 3 and `sha256sum`. The script runs `npm ci` for a UI plugin. It writes
a local ZIP and catalogue under `bin/plugins`. Nothing is uploaded.

```sh
CGO_ENABLED=0 go build -o bin/stack-orchestrator-server ./cmd/stack-orchestrator-server
os=$(go env GOOS)
arch=$(go env GOARCH)
version=$(jq -r .version plugins/hello/plugin.json)
GITHUB_REPOSITORY=literallyJoel/stack-orchestrator PLUGIN_TARGETS="$os/$arch" \
  bash build/plugin-release.sh "plugin-hello/v$version" bin/plugins
```

In the same shell, install and call the server part in a temporary app
directory. Expect `"Hello, Ada!"`. The subshell keeps your usual app settings
in effect when the example finishes.

```sh
(
  set -e
  STACK_ORCHESTRATOR_DIR=$(mktemp -d)
  export STACK_ORCHESTRATOR_DIR
  server=./bin/stack-orchestrator-server
  echo "Using $STACK_ORCHESTRATOR_DIR"
  "$server" plugins install "$PWD/bin/plugins/plugin-hello-$version-$os-$arch.zip"
  "$server" plugins enable hello
  "$server" call hello.Greet Ada
  "$server" stop
)
```

If startup fails, set `STACK_ORCHESTRATOR_DIR` to the printed path and run
`./bin/stack-orchestrator-server plugins logs hello`. Check the manifest’s
command path and the version reported by the executable.
The [handshake](protocol.md#starting) uses a Unix socket. The host captures
[logs](protocol.md#logs) from both stdout and stderr.

## Build outside this repository

The host discovers plugins from installed archives. You can keep the entire
plugin in your own repository. For Go, put [plugin.go](../../plugins/hello/plugin.go)
next to `plugin.json`. Its embedded manifest gives both commands the same
ID and version. Each command calls `plugin.Manifest.New()`, registers its
handlers and calls `p.Main()`. Other languages can use the [wire protocol](protocol.md)
directly.

To try this with Hello, set `host` to an absolute path to a checkout containing
the SDK. Run the following from an empty directory outside the checkout.
The local Go replacement and npm tarball let you use a development SDK without
publishing either package.

```sh
cp -R "$host/plugins/hello/." .
go mod init example.org/hello
for file in server/main.go desktop/main.go; do
  sed 's|github.com/literallyJoel/stack-orchestrator/plugins/hello|example.org/hello|g' "$file" > "$file.tmp"
  mv "$file.tmp" "$file"
done
go mod edit -replace "github.com/literallyJoel/stack-orchestrator=$host"
go mod tidy
go build -o bin/hello ./server
go build -o bin/hello-desktop ./desktop
tools=$(npm pack "$host/plugins/ui" --silent)
npm install --save-dev "./$tools"
npm run build
mkdir -p package/ui
cp plugin.json package/
cp -R bin package/
cp -R ui/dist/. package/ui/
(cd package && zip -qr ../hello.zip plugin.json bin ui)
```

Install the absolute path to `hello.zip` with the server CLI as above. The
archive root contains `plugin.json`, the declared commands under `bin/`, and
`ui/chunks.json` alongside the hashed files. Omit parts your plugin doesn't use.
When distributing a Go plugin, depend on a tagged SDK revision containing
the APIs you use and remove the local replacement. Keep imports of the host
under `github.com/literallyJoel/stack-orchestrator/pkg/`. Integrate with other
plugins through manifest declarations, events and RPC.

## Find the right contract

| Task | Reference |
| --- | --- |
| Declare methods, permissions, dependencies or optional features | [Manifest](manifest.md) and [JSON Schema](manifest.schema.json) |
| Implement the handshake or diagnose an error code | [Protocol](protocol.md) |
| Start jobs, work with repos, request approval or run a gate | [Core API](core-api.md) |
| Use local prompts, credentials or a connection transport | [Desktop API](desktop-api.md) |
| Add a page, badge, settings section or dialog | [UI slots](ui-sdk.md#slots) and [bundle build](ui-sdk.md#building-a-bundle) |
| Add a handoff provider | [Provider contract](../../plugins/handoff/docs/handoff-provider.md) |
| Extend Deploy | [Rollout steps](../../plugins/deploy/docs/deploy-step.md), [preview](../../plugins/deploy/docs/deploy-preview.md) and [phase events](../../plugins/deploy/docs/deploy-phase.md) |

## Change a contract

A plugin’s [release version](../releases.md) identifies its package. Its
`contracts` ranges specify which host APIs it can use. Follow the
[compatibility rules](protocol.md#versions) when changing an API. Update
the relevant spec’s `Version:` line and the version the host advertises
in [host.go](../../internal/plugin/host/host.go),
[desktop-api.version](../../internal/plugin/host/desktop-api.version) or
[launch.go](../../internal/plugin/protocol/launch.go). For the UI SDK, keep
[the exported version](../../frontend/src/sdk/index.ts) in sync too.

Run only the command for the contract you changed. Review the resulting
signature diff before committing it with the spec and implementation.

```sh
go test ./internal/coreapi -args -ginkgo.label-filter=golden -update
go test ./internal/desktopapi -args -ginkgo.label-filter=golden -update
UPDATE_GOLDEN=1 npm test -w frontend -- ui-sdk.golden
```

For a manifest change, check the schema, the worked example and the in-tree
manifests together with `go test ./pkg/pluginsdk/manifest ./plugins`.
