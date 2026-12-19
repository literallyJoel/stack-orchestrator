# Working on Stack Orchestrator

Read [development](docs/development.md) for local setup and [writing a plugin](docs/plugins/README.md) for the contracts and a runnable example.

## Keep plugins independently buildable

- Treat each `plugins/<id>` as a separate project. Its Go code and tests can use its own packages, public host packages under `pkg/` and external modules. Keep the host free of plugin implementation imports and registration lists. Use manifest capabilities, contributions, events and RPC for integration.
- Put reusable plugin contracts in `pkg/pluginsdk`. Keep host policy, storage implementation and supervision private. Expose only the types and operations a plugin needs. Public signatures must use types a plugin can name. Use `plugintest.Isolate` when tests need a real plugin data directory or workspace.
- Keep `plugin.json` and its embedded identity together at the plugin root. Build declared commands from `server/` and `desktop/`. Use `plugin.Manifest.New()` and derive any advertised software version from the same manifest. Pass the plugin root to `plugintest.Build` and use the manifest version in fixtures that build real plugins.
- Keep package versions separate from API and protocol versions. Use the release helpers for stable app and plugin tags. Verify desktop API metadata belongs to the requested release. Follow [the contract checks](docs/plugins/README.md#change-a-contract) when changing a wire type.

## Runtime and UI

- Use `p.Main` with cleanup callbacks for Go commands. Scope connection work to `OnConnect`, calls to their request context and long jobs to `RunJob`. Cancel and join background work on shutdown, including disconnects and failed startup. Tie upgraded WebSockets to the connection context. Use `ReportWarning` for recoverable service failures and clear it on recovery.
- Resolve user-installed tools with `pkg/sysenv` so desktop launches and terminals see the same tools. Preserve useful execution errors and keep secrets out of logs.
- Publish feature changes when availability **or the reason** changes. Cover install, enable, disable and removal of optional dependencies.
- Import UI through the host SDK and declare shared build and query helpers in the plugin's own package. Use a dev dependency if only the build imports the helper. Use the `@stack-orchestrator/plugin-ui/vite` helper and `plugin-chunks` for packaged builds. Avoid imports into the frontend source tree or repository scripts.
- Use `useCall` or `useQuery` for plugin reads. Show loading, failures and a retry where useful. Keep optional suggestions non-blocking. Check permissions per action, prevent overlapping writes and preserve edits on failure. Normalize RPC errors at the SDK boundary.

## Verify changes

- Exercise observable behavior in Ginkgo and Vitest. Run `go test ./plugins ./pkg/pluginsdk/... ./plugins/...` for plugin changes. For a shared SDK or packaging change, also try the [standalone build](docs/plugins/README.md#build-outside-this-repository).
- Run `npm run check -w frontend` for desktop and web, `npm run build -w plugins --if-present` for plugin bundles and `go test -race -vet=all ./...` after building the frontend. Regenerate Wails bindings when exported types move.
- When build paths move, check the release scripts, CI, Docker build context, Dependabot, embedded assets and documentation. For changes to the managed Logs pipeline follow [its integration test instructions](plugins/logs/README.md).
