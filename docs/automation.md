# Automating a stack

Commands run as the workspace user on the **selected server**. Test them
there with the same credentials. Keep interactive sign-in out of unattended
steps and review commands imported from teammates before enabling them.

## Steps, checks and hooks

| When you need to… | Use | Working directory |
| --- | --- | --- |
| Diagnose a missing dependency and offer a fix | **Checks → Configure checks** | Folder of the first base Compose file |
| Prepare a branch before a build or run a command after startup | **Steps** in an overlay | That repository’s worktree |
| Supply generated Compose files, variables or credentials | **Compose hook** in stack settings | Folder of the first Compose file for that operation |
| Block an operation if a condition fails | A plugin [gate](plugins/core-api.md#gates) | The plugin controls what runs |

### Checks

Give each check a stable ID and one actionable condition. For instance, a
`docker-ready` check can run `docker info >/dev/null` and suggest starting the
engine if it fails. Exit code zero passes. Other exit codes produce a failure
or a warning according to the definition. Timeouts and launch failures are
execution errors. The checks themselves work without a working Compose hook.

Checks and fixes receive `ORCHESTRATOR_WORKSPACE` and `ORCHESTRATOR_STACK`.
Use **Add fix option** for a non-interactive remedy. After confirmation the
app runs the fix and rechecks that finding. **Job output** contains the logs.

The editor keeps your draft open if another client changes the checks. Copy
the edits you want to keep, reopen **Configure checks** and apply them to the
latest list. Scripts that read, modify and save checks can use the same guard
with `StackService.EditChecks(stackID, original, updated)`. The older
`StackService.SetChecks(stackID, updated)` replaces the list unconditionally.

### Overlay steps

Pre-steps run after worktrees exist and before Compose recreates services.
Post-steps run after the services start. A step can be a script path such as
`scripts/setup.sh` or shell commands such as `npm ci`. Steps use `sh` and
stop on failure. A failed post-step can leave containers running the new code.
Inspect **Jobs** and the service logs before retrying.

Overlay environment values can use `{overlay}` for the overlay folder and
`{worktree:payments}` for a repo’s worktree. These variables reach steps and
Compose. Pass a variable through in the Compose file if a container needs it.

### Compose hooks

Use the file picker for static overrides. A hook is useful when the file list
depends on the selected branches. It runs during inspection too, so keep it
safe to repeat. The hook has 30 seconds to read one JSON object from stdin and
write one JSON object to stdout. Send diagnostics to stderr.

For example, an activation can supply this input. The three overlay fields
(`overlay`, `worktrees` and `branches`) are absent for the main checkouts.

```json
{
  "workspace": "/work/market",
  "project": "market",
  "files": ["/work/market/compose.yaml"],
  "profiles": ["dev"],
  "overlay": "gift-cards",
  "worktrees": {"payments": "/work/market/.worktrees/gift-cards/payments"},
  "branches": {"payments": "feat/card-balance"}
}
```

All output fields are optional. Return `{}` when nothing needs to change.

```json
{
  "files": ["generated/dev.compose.yaml"],
  "environment": {"LOCAL_MODE": "1"},
  "secretCommands": {"GH_TOKEN": ["gh", "auth", "token"]}
}
```

Files must already exist. Relative paths resolve from the hook’s working
directory. They’re appended in order before the generated overlay override.
Overlay variables take precedence over the hook’s environment.

Each credential command runs directly from its argument list when Compose
needs to start or build services. It must print one non-empty line. Use
`${GH_TOKEN:-}` in Compose so inspection can succeed without fetching the
token. The app redacts the value from the operation’s output. Keep secrets
out of hook files, overlay settings and script output.

## Command line

Run the [server CLI](servers.md#install-the-server-by-hand) on the machine
that owns the workspace. Use `methods` to check the signatures for that
build, including installed plugins. Read `activeStackId` from the settings
before substituting your own stack ID for `market`.

```sh
stack-orchestrator-server methods
stack-orchestrator-server call SettingsService.Get
stack-orchestrator-server call StackService.Status market
```

Pass strings directly, other arguments as JSON and `-` to read one argument
from stdin. A call starts the server if needed and rejects a different
running build. When a method returns a job, `call` streams output to stderr,
writes the final state as JSON to stdout and exits non-zero on failure.
Use `call --no-wait` to return the job immediately.

**Local CLI calls have the server user’s full access and bypass MCP
confirmations.** For CI, use a dedicated SSH key with a forced command in the
server account’s `~/.ssh/authorized_keys`. This example allows one method.
Replace the path and public key with your own.

```text
command="/home/deploy/.local/bin/stack-orchestrator-server restricted deploy.Rollout",restrict ssh-ed25519 AAAA… ci
```

The restriction applies to method names. The key can still choose any stack
and ref that `deploy.Rollout` accepts. For a stack with a single repository,
a deployment step can use `ssh deploy@vps call deploy.Rollout market "$GITHUB_SHA"`.
The command waits for the rollout and fails if the rollout fails.

## Deployments

Enable the [Deploy plugin](servers.md#add-a-plugin) (`deploy`). Map the
stack’s services to repositories and deactivate any overlay. **Deploy**
fetches the mapped repos, checks out the requested ref in each, builds
images and starts the stack. For multiple repos, supply a ref they all have,
such as a shared release tag. Follow progress under **Deployments** and **Jobs**.

- **Rollback** restores the preceding images and keeps the Git checkouts.
  It does not undo database changes. A Blue-green swap can run the migration
  command from the restored image. A second rollback swaps the images back.
- The default Compose strategy recreates containers. To overlap old and new
  containers, choose **Settings → Workspace → Strategies → Blue-green** for
  a service with a health check and a `traefik.enable` label. The new version
  must pass its check before the old one stops. Allow the old service time
  to drain in-flight requests.
- Set gate order under **Gates** on the stack. [Deploy migrations](../plugins/deploy-migrations/README.md)
  runs before a Blue-green replacement starts, while the old containers still serve requests.
  Recreate and starts without a running container skip this gate.
  Keep schema changes compatible with both versions.

## Connect agents

- **Agent tools** (`agents`) manages Claude Code, Codex and [OpenCode 2](https://opencode.ai/docs/).
  Earlier installers offered OpenCode 1 (`opencode-ai`). Replace it with
  `@opencode/cli` for managed sign-in and select **Check again**. Sign
  in through **Settings → Agents**. These accounts are separate from the
  agents’ usual sign-ins.
  Agent tools reads the login shell’s `PATH` and runs npm directly on the
  server. For settings such as a custom registry, use the server user’s
  [`~/.npmrc`](https://docs.npmjs.com/cli/v11/configuring-npm/npmrc/).
  Variables exported only by shell startup scripts won’t reach npm.
- **Agent connection** (`mcp`) requires Agent tools. For agents on the
  server, enable the server plugin and configure **Agents on the server**.
  This is where you review tool confirmations and activity.
- For local agents, install Agent connection in the desktop app. Under
  **Agents on this computer**, choose the configurations to update and save.
  The `stack-orchestrator-client` MCP entry connects through the running
  desktop app to whichever server is selected. For manual setup, enable
  **Allow manual MCP configuration**, save and use the displayed URL with
  Streamable HTTP and the `Authorization: Bearer <token>` header.
- **Handoffs** (`handoff`) needs Agent tools. Choose providers and fallbacks
  in **Settings → Handoffs**. Provider changes save automatically. When
  editing a model and its backups, choose **Save models** to apply them
  together. Use **Commit with** or **Merge with** in
  **Repos**, or **Hand off** in a worktree for a custom prompt. Enable
  **T3 Code** (`t3`) to use T3 threads as a provider. After pasting the
  sign-in code, choose **Supervised** or higher to start threads. Read-only
  access still lets you browse projects and open linked threads. If T3 has
  no models, enable one in T3 Code and select **Check for models** in
  Stack Orchestrator. Once an agent links its thread using `t3.link_thread`,
  the overlay offers **Open thread**.

For the tools available to agents, see the [core tool definitions](../internal/server/testdata/mcp-tools.json)
and each enabled plugin’s manifest. When patching a stack with
`stack_config_update`, omit fields you want to preserve. A supplied file
list, profile list, service mapping or set of checks replaces the whole field.
When creating a stack, use a distinct name and keep the returned ID for later
calls. Renaming a stack preserves its ID. Two names such as `Store API` and
`Store-API` can generate different IDs even though they share a slug.

When an agent needs permission, choose **Review** in the app. Use the
arrows to switch between requests. Closing the dialog leaves the request
pending. Answer on any connected device with permission to approve it.
The request expires after ten minutes or when the workspace or stack changes.

On macOS, the **Stacks** menu shows pending approvals even when the window
is hidden. Launch the packaged app with
`open -a "Stack Orchestrator" --args --menu-bar` to start in the menu bar.
