# Core API

Version: 0.1.0

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used.

The methods and events a plugin's server part may use. They are a curated set,
separate from the app's own services: plugins never reach `internal/server`
types, and the app's services can change without breaking plugins. Versions
follow `protocol.md`, "Versions"; `internal/coreapi/testdata/core-api.golden`
holds the shape of this version.

This version holds what the plugin host and moving T3 out need. Later tasks
add to it.

## Conventions

- Methods are `<namespace>.<method>` and take their arguments as a JSON array,
  in the order listed. A `?` marks an argument that may be `null`.
- Types are written as TypeScript, describing the JSON. Times are RFC 3339
  strings.
- Error codes are the protocol's (`protocol.md`, "Errors"). A method that fails
  for its own reasons returns code 1 with a message fit to show the user.
- A call into a namespace that needs a capability the manifest does not declare
  fails with code 3.
- Core API methods never ask for approval themselves. A plugin asks with
  `approvals.request` before it does something the user should allow, such as
  an agent's tool call.

## Caller

The core knows who made every call: `app`, `cli`, `plugin:<id>`, `web:<user>`
or `agent:<client>`. A plugin's calls are `plugin:<id>`, set from its stream, and a
plugin cannot claim to be anyone else, except through `forward.call` (below),
which only a plugin with the `forwardCalls` capability may use. A tool an agent
calls on the MCP server runs as `agent:<client>`, named by the client the agent
connected with, and its method (see Tools) sees that caller. The plugin that
serves agents makes such a call with `tools.call`, which needs the `agentCalls`
capability. The core's audit log records the caller that relayed each entry.

## Types

```ts
type ItemRef = { kind: "overlay"; id: string };

type Job = {
  id: string;
  title: string;
  status: "running" | "succeeded" | "failed" | "cancelled";
  startedAt: string;
  endedAt: string; // the zero time, 0001-01-01T00:00:00Z, while running
  error?: string;
};

type StatsSnapshot = {
  time: string;
  stackId: string;
  containers: ContainerStats[]; // empty when the stack is not running
  host: HostStats;
};

type ContainerStats = {
  service: string; // the Compose service
  container: string; // the container's name
  cpuPercent: number; // of one CPU, as docker stats reports it
  memoryBytes: number;
  memoryLimitBytes: number;
  networkInBytes: number;
  networkOutBytes: number;
  restarts: number;
};

type HostStats = {
  cpuPercent: number; // of all CPUs
  memoryUsedBytes: number;
  memoryTotalBytes: number;
  diskUsedBytes: number; // the filesystem holding the workspace
  diskTotalBytes: number;
};
```

## Methods

### Settings

Base set; no capability needed. The plugin receives its settings in the
handshake and in `settings.changed`, so there is no method to read them.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `settings.set` | `values: object` | `null` | 1 when `values` does not match the manifest's `settings` schema; the message names the field |

Replaces the plugin's settings with `values`, after filling in defaults. A
`writeOnly` (secret) property left out of `values` keeps its stored value; an
empty string removes it. Plain properties go to
`<appDir>/plugins/settings/<id>.json` (mode 0600); secret ones to the keychain
(see Secrets). Sends `settings.changed` to the plugin.

### Jobs

Base set. A plugin job appears in the app's jobs panel like any other, and
apps follow it through the usual job events.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `jobs.start` | `title: string` | `Job` | — |
| `jobs.log` | `id: string, line: string` | `null` | 1 when the job is not running |
| `jobs.finish` | `id: string, error: string` | `Job` | 1 when the job is not running; 3 when another caller started it |

- `jobs.start` creates a running job owned by the plugin. It runs until the
  plugin finishes it, the user cancels it, or the plugin stops.
- `jobs.log` adds one line of output. It works on any running job, so a
  plugin can write into a job the core started and passed to it, such as a
  handoff's.
- `jobs.finish` ends the plugin's own job: an empty `error` succeeds, any other
  fails with that error.
- When the user cancels a plugin's job, the job ends as cancelled at once and
  the plugin receives `jobs.cancel`. When a plugin stops or crashes, its running
  jobs fail with "the `<id>` plugin stopped".

### Clients

Base set.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `clients.openURL` | `url: string` | `null` | 1 unless the URL is `http` or `https` |

Asks every connected app to open the page in the user's browser, as the
server's own sign-in flows do today. The server may be on another machine, so
this is how a plugin shows a page to the user.

### Secrets

Capability `secrets`. Values the plugin makes itself, such as a sign-in token,
kept in the keychain under the service `stack-orchestrator.plugin.<id>` with the
name as the account. Settings marked `writeOnly` live in the same service under
the account `setting:<property>`, which `secrets.*` names cannot reach.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `secrets.get` | `name: string` | `string \| null` | 1 when the keychain fails |
| `secrets.set` | `name: string, value: string` | `null` | 1 when the keychain fails |
| `secrets.delete` | `name: string` | `null` | 1 when the keychain fails; a missing secret is not an error |

`name` is 1 to 64 letters, digits, `-` and `_`. Values go only to the
plugin's own stream, and never appear in logs, the audit log or errors.

### Annotations

Capability `annotations`. Namespaced data a plugin attaches to a core item. In
this version the only item kind is `overlay`. Annotations are stored with the
item in the workspace settings and removed with it.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `annotations.get` | `item: ItemRef, key: string` | `any \| null` | 1 when the item does not exist |
| `annotations.set` | `item: ItemRef, key: string, value: any` | `null` | 1 when the item does not exist or `value` does not match the key's schema; 3 when the key is not one the plugin declares |
| `annotations.delete` | `item: ItemRef, key: string` | `null` | 1 when the item does not exist; 3 as for `set` |

- Any plugin may read any key; a plugin may set or delete only keys it
  declares in its manifest's `annotations`.
- After a change the core broadcasts `annotations.changed`,
  `{item: ItemRef, key: string, value: any | null}`, to apps, and item slots
  receive the new annotations. Plugins do not receive it in this version.

### Stats

Capability `stats`.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `stats.snapshot` | `stackId: string` | `StatsSnapshot` | 1 when the stack does not exist or Docker cannot be reached |
| `stats.watch` | `on: boolean` | `null` | — |

- `stats.snapshot` with an empty `stackId` reports the active stack.
- While a plugin watches, it receives `stats.sample` every 5 seconds, for the
  active stack. Watching ends with `stats.watch(false)` or when the plugin's
  stream closes. The core stops sampling 30 seconds after its last watcher,
  app or plugin, stops.

### Approvals

Base set. The core asks the user before an action that changes state or
interrupts their work, whether the app's toast, the menu bar or a desktop
notification shows the request.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `approvals.request` | `action: string, badge: string, summary: string` | `boolean` | 1 when `action` is empty or `badge` is not `reversible` or `interrupting` |

- `action` is the name shown to the user, such as `deploy.rollout`. `summary`
  is one line of detail and must not hold secrets.
- The call waits until the user answers. It returns `true` when they approve
  and `false` when they deny, when the request times out after 10 minutes, or
  when the plugin's stream ends or the user changes stack or workspace.
- The core records every answer in its audit log with the caller
  `plugin:<id>`, the action and the badge.

### Compose

Capability `compose`. The primitives a swap strategy (below) replaces a
service's containers with. The core owns Compose, so these and `stacks.*`
(below) are a plugin's only way to act on a stack's containers. Each acts only
on the stack's own containers, takes a running job (usually the `job` of the
call the core made to the plugin), writes its output into it, and stops if the
job is cancelled. Output and errors have the stack's secrets redacted.

```ts
type Alongside = {
  old: string[]; // the service's containers before, by full ID
  new: string[]; // the containers it started
};
```

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `compose.startAlongside` | `stackId: string, service: string, job: string` | `Alongside` | 1 when Compose fails or the job is not running |
| `compose.waitHealthy` | `stackId: string, containers: string[], timeoutSeconds: number` | `null` | 1 when a container is unhealthy or stopped, the timeout passes, or one is not the stack's |
| `compose.stopContainers` | `stackId: string, containers: string[], job: string` | `null` | 1 when one is not the stack's, Docker fails or the job is not running |
| `compose.runOneOff` | `stackId: string, service: string, command: string[], job: string` | `null` | 1 when the command exits non-zero, with its exit status, or the job is not running |

- `compose.startAlongside` starts as many new containers of the service as it
  has, from its current configuration (such as a newly built image), next to
  the old ones, which keep running. With none, it starts the service as
  `up` would. Its dependencies are left alone.
- `compose.waitHealthy` waits until each container is healthy, or running when
  it has no health check, and fails as soon as one is unhealthy or stopped.
- `compose.stopContainers` stops each container within its stop grace period,
  then removes it.
- `compose.runOneOff` runs `command` in a throwaway container of the service,
  with its image and environment, on the stack's network, without starting its
  dependencies, and removes the container afterwards.
- Container IDs are the full IDs `compose.startAlongside` returns.

### Stacks

Capability `stacks`. The operations on a stack a user starts from the app,
for a plugin that drives them, such as a deploy plugin. Each that takes a
`job` runs inside that running job, writes its output into it, and stops if
the job is cancelled. Output and errors have the stack's secrets redacted.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `stacks.checkout` | `stackId: string, ref: string, job: string` | `{[repo: string]: string}` | 1 when a fetch or checkout fails, a repo has no commit `ref`, the stack's services have no repos, an overlay is active, another operation holds the stack, or the job is not running |
| `stacks.buildInJob` | `stackId: string, job: string` | `null` | 1 when Compose fails, another operation holds the stack, or the job is not running |
| `stacks.upInJob` | `stackId: string, job: string` | `null` | 1 as `stacks.buildInJob`, and when a strategy or gate stops the start |
| `stacks.images` | `stackId: string` | `{[service: string]: string}` | 1 when the stack does not exist or Docker cannot be reached |
| `stacks.tagImages` | `stackId: string, images: {[service: string]: string}, tag: string, job: string` | `null` | 1 when a service is not one the stack builds, an image does not exist, or the job is not running |

- `stacks.buildInJob` and `stacks.upInJob` have the suffix because `stacks.build`
  and `stacks.up` are the methods behind the `stack_build` and `stack_up` tools
  ("Tools", below), which start a job of their own.
- `stacks.checkout` fetches `origin`, where there is one, in each repo the
  stack's services come from, then checks out `ref`, detached: anything Git
  resolves to a commit, such as a commit hash, a tag or `origin/main`. It
  returns the commit each repo is at, by repo name.
- `stacks.buildInJob` builds the stack's images, as **Build** does.
- `stacks.upInJob` starts the stack as **Start** does: the `stack.*` gates, then
  each service with a swap strategy swapped by it, then Compose for the rest.
  A picked strategy that cannot run refuses, as it does for the command line,
  unless the stack falls back to recreate.
- `stacks.images` returns, by image ID, the image each running service that
  the stack builds runs now. Services that use an image they do not build are
  left out.
- `stacks.tagImages` names each image, an ID or a name, after its service's
  image: with `tag` in place of the name's own tag, or as the name itself when
  `tag` is `""`, so the next start runs it. A plugin keeps images it may go
  back to under a tag of its own, so Docker does not remove them.

### Extension points

Base set. Calls for the owner of an extension point (manifest.md, "Extension
points"); a plugin may make them only for points its manifest defines, and
otherwise gets error 3.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `points.contributors` | `point: string` | `string[]` | 1 when the user's pick for an exclusive point cannot serve it; 3 when the caller does not own the point |
| `points.call` | `plugin: string, method: string, args: any[]` | `any` | 3 when the caller does not own the point or `plugin` is not one of its contributors; otherwise the contributor's result or error, unchanged |

- `points.contributors` returns the IDs of the running plugins to call, in
  order: for an additive point, every one that contributes it with a range
  that allows the point's version; for an exclusive point, the one the user
  picked in Settings. With none picked, the list is empty and the owner handles
  the call itself. A pick that is not running or does not allow the point's
  version is an error, so the owner can ask the user rather than fall back.
- `points.call` sends one of the point's calls, `method` being
  `<point>.<Call>`, to a plugin that `points.contributors` lists, with `args`
  as its parameters.

### Forward

Capability `forwardCalls`. For a plugin that brings users to the server in
another way, such as the web plugin serving the app to a browser.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `forward.call` | `user: string, method: string, args: any[]` | `any` | 1 when `user` is empty; 3 when the user's role does not allow the method; otherwise the method's result or error, unchanged |
| `forward.watch` | `on: boolean` | `null` | — |

- `forward.call` makes the call as the caller `web:<user>`, to any method an
  app may call: the server's own services (`StackService.List`) and plugin
  methods (`<id>.<Method>`). The core checks the user's role first, then
  routes the call.
- A role is a list of method patterns: viewer (the methods that change nothing:
  the server's reads, and the plugin methods whose manifests say `readOnly`),
  operator (also the stack, overlay and job services and the `deploy` plugin)
  and admin (everything). The core reads which role a user has from the
  forwarding plugin's settings, `viewers`, `operators` and `admins`, each a
  list of user names separated by commas. A user in none of them may call
  nothing. A user in several has the greatest role.
- The core records each call that changes something in its audit log with the
  caller `web:<user>`, and each such call the role refused. Reads are not
  recorded. A plugin method is a read if its manifest says `readOnly`, and
  otherwise a change.
- `ServerService.Permissions` returns the method patterns the caller may use,
  `["*"]` for anyone but a web user.
- While a plugin watches, it receives `forward.event`, `{name: string, data:
  any}`, for every event the core sends the apps. Watching ends with
  `forward.watch(false)` or when the plugin's stream closes.

### Events

Capability `events`.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `events.watch` | `names: string[]` | `null` | 3 when the plugin does not declare the capability |

- While a plugin watches a name, the core sends it each broadcast with that
  name, as an event of the same name with the same data the apps get. The events
  are listed under "Events to plugins".
- A call replaces the plugin's list of names; an empty list stops watching.
  Watching also ends when the plugin's stream closes.

### Tools

Capability `tools`, for plugins; an agent's call through the MCP server needs
none. The methods behind the core's MCP tools, one per tool, so a plugin
can do what an agent can. Each takes one argument, an object with the tool's
arguments, and returns what the tool returns, as the MCP server shows agents.
A method is named after its tool: the tool's first word is the namespace,
plural where there are many of them (`overlay_list` is `overlays.list`), and
the rest is the method, in camelCase. `notify`, `request_review` and
`report_progress`, which tell the user something, are `messages.*`.

```ts
// What a method that starts a job returns. `next` tells an agent to call
// job_wait.
type StartedJob = { job: Job; next: string };

// What checks.report, checks.run and checks.fix return.
type CheckReport = {
  stack: string;
  counts: Record<string, number>; // by status
  findings: object[]; // all of them with `all`, otherwise those needing action
  job?: string;
  jobStatus?: string;
  error?: string;
};
```

`tools.list` returns the core's tools as a manifest declares its own in
`mcp.tools` (manifest.md), with the method each calls, so a plugin that offers
agents tools can offer these too:

```ts
type CoreTool = {
  name: string;
  description: string;
  input: object; // the JSON Schema of the arguments
  badge: "read" | "reversible" | "interrupting";
  askFirst: boolean; // the default of the "Ask first" switch
  method: string; // the core API method that runs it
};
```

| Method | Arguments | Result |
| --- | --- | --- |
| `tools.list` | none | `CoreTool[]` |

| Method | Tool | Arguments | Result |
| --- | --- | --- | --- |
| `workspace.describe` | `workspace_describe` | `{}` | `{workspaceRoot, worktreeFolder, repos, stacks, activeStack, activeOverlay, overlays}` |
| `workspace.set` | `workspace_set` | `{path}` | `{workspaceRoot}` |
| `stacks.describe` | `stack_describe` | `{stack?}` | `{id, name, composeFiles, profiles, envFile, services}` |
| `stacks.configGet` | `stack_config_get` | `{stack?}` | The saved stack |
| `stacks.configUpdate` | `stack_config_update` | `{stack?, create?, name?, projectName?, composeHook?, composeFiles?, profiles?, serviceRepos?, serviceTags?, checks?}` | The saved stack |
| `stacks.status` | `stack_status` | `{stack?}` | The stack's containers and their state |
| `stacks.select` | `stack_select` | `{stack}` | `{activeStack}` |
| `stacks.up` | `stack_up` | `{stack?}` | `StartedJob` |
| `stacks.down` | `stack_down` | `{stack?}` | `StartedJob` |
| `stacks.build` | `stack_build` | `{stack?}` | `StartedJob` |
| `stacks.restart` | `stack_restart` | `{stack?, service}` | `StartedJob` |
| `env.requirements` | `env_requirements` | `{stack?}` | `{stack, variables: {name, hasDefault, files, inEnvFile, inOverlay}[], note}` |
| `tags.get` | `tags_get` | `{kind, stack?}` | Tags by item ID |
| `tags.set` | `tags_set` | `{kind, stack?, id, tags}` | Tags by item ID |
| `repos.status` | `repo_status` | `{repo}` | Branch, ahead and behind, changed and conflicted counts, and worktrees |
| `repos.branches` | `repo_branches` | `{repo}` | Local and remote branches |
| `repos.dependencies` | `repo_dependencies` | `{repo, stack?}` | `{repo, services, relatedRepos, basis}` |
| `repos.fetch` | `repo_fetch` | `{repo}` | `StartedJob` |
| `repos.checkpoint` | `repo_checkpoint` | `{repo}` | `StartedJob` |
| `repos.createBranch` | `repo_create_branch` | `{repo, branch, base?}` | `{repo, branch, created}` |
| `repos.update` | `repo_update` | `{repo, stash?}` | `StartedJob` |
| `overlays.list` | `overlay_list` | `{}` | The overlays, which is active, and their worktrees |
| `overlays.examples` | `overlay_examples` | `{}` | `{id, repos, envNames}[]` |
| `overlays.preview` | `overlay_preview` | `{id}` | What activating it would rebuild, add or recreate |
| `overlays.changes` | `overlay_changes` | `{id, repo}` | `{overlay, repo, path, status, diffStat}` |
| `overlays.create` | `overlay_create` | `{id, name?, repos: {repo, branch, pre?, post?}[], env?, update?}` | `{id, repos, activated}` |
| `overlays.setBranch` | `overlay_set_branch` | `{id, repo, branch}` | `StartedJob` |
| `overlays.activate` | `overlay_activate` | `{id}` | `StartedJob` |
| `overlays.deactivate` | `overlay_deactivate` | `{}` | `StartedJob` |
| `overlays.restorePrevious` | `overlay_restore_previous` | `{}` | `StartedJob` |
| `checks.report` | `checks_report` | `{stack?, all?, waitSeconds?}` | `CheckReport` |
| `checks.run` | `checks_run` | `{stack?, all?, waitSeconds?}` | `CheckReport` |
| `checks.fix` | `checks_fix` | `{stack?, check, job, fix?, waitSeconds?}` | `CheckReport` |
| `jobs.list` | `job_list` | `{}` | `Job[]` |
| `jobs.output` | `job_output` | `{id}` | `string[]` |
| `jobs.wait` | `job_wait` | `{id, timeout?}` | `{job, next}` while it runs, then `{job, logTail}` |
| `jobs.cancel` | `job_cancel` | `{id}` | `null` |
| `messages.notify` | `notify` | `{message, tone?}` | `{shown}` |
| `messages.requestReview` | `request_review` | `{overlay, summary}` | `{requested}` |
| `messages.reportProgress` | `report_progress` | `{target, message}` | `{recorded}` |

- Arguments and results are exactly the tools'; the MCP server's tool list
  describes each argument. A `?` marks one that may be left out. Errors are
  code 1, with the message the tool gives an agent.
- `stack` left out means the active stack.
- `env.requirements` and `overlays.examples` give the names of variables,
  never their values. `overlays.list` and `workspace.describe` show overlays
  as the app's overlay list does, env included.
- `jobs.cancel` cancels only jobs these methods started. The `jobs.cancel`
  event is a different thing: the core telling a plugin its own job was
  cancelled.
- `overlays.activate`, `overlays.deactivate` and `overlays.restorePrevious`
  remember the overlay they switched from, which `overlays.restorePrevious`
  goes back to.
- Like the rest of the core API, calls to these methods are not recorded in
  the audit log; the MCP server records each tool call an agent makes.
  `messages.reportProgress` writes its note there itself.
- The methods do not ask for approval: the plugin that serves agents asks
  before it calls them for an agent (see "Serving agents"), and any other
  plugin asks with `approvals.request`.

### Serving agents

Capability `agentCalls`, for the plugin that runs the MCP server agents connect
to, which is the `mcp` plugin. It lets the plugin act as the agents it serves:
`tools.call` runs a tool with the caller `agent:<client>`, as if the agent had
made the call, so a tool that treats agents differently, or the audit log, sees
the agent. The user grants it by enabling the plugin, as for `forwardCalls`. It
is not part of `tools`, which lets a plugin call the tools as itself. A plugin
that needs `agentCalls` also needs `tools` to list the core's tools.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `tools.plugins` | none | `ManifestTool[]` | 3 without the capability |
| `tools.approve` | `client: string, tool: string, badge: string, summary: string` | `boolean` | 1 when `client` is empty or `badge` is not `reversible` or `interrupting`; 3 without the capability |
| `tools.call` | `client: string, tool: string, input: object` | The tool's result | 1 when `client` is empty or there is no such tool, or the tool's own error; 3 without the capability |
| `tools.audit` | `limit: number` | `AuditEntry[]` | 3 without the capability |

- `tools.plugins` returns the tools the running plugins declare in
  `mcp.tools` (manifest.md), each with its `askFirst` default filled in. The
  core's own tools come from `tools.list`. A plugin offering both reads both
  again whenever it receives the `plugin.state` event (`events.watch`).
- `tools.approve` asks the user to allow `client`'s call of `tool` in the way
  `approvals.request` does, with the agent named as the client in the app's
  toast, menu and notifications. It returns `false` when the user declines, the
  request times out, or the stream ends. A decline is recorded in the audit log;
  an approved call is recorded by `tools.call`.
- `tools.call` runs a core tool through its method, or another plugin's tool,
  as the caller `agent:<client>`, and records the call in the audit log with the
  client, the plugin that relayed it, the tool, its badge, a summary of the
  arguments (secrets, and the values of `env`, left out) and how it ended.
- `tools.audit` returns the most recent entries of that log, newest first.

```ts
type ManifestTool = {
  name: string;
  description: string;
  input: object;
  badge: "read" | "reversible" | "interrupting";
  askFirst: boolean;
};
```

## Events to plugins

The core sends a plugin only events addressed to it: its own settings and jobs,
the stats and forwarded events it watches, and the broadcasts it names with
`events.watch`. There is no other subscription in this version.

| Event | Data | Sent to |
| --- | --- | --- |
| `settings.changed` | The plugin's settings object, secrets included | The plugin, after any change to its settings |
| `jobs.cancel` | `{id: string}` | The plugin that started the job, when the user cancels it |
| `stats.sample` | `StatsSnapshot` | Each plugin watching stats |
| `forward.event` | `{name: string, data: any}` | Each plugin watching with `forward.watch` |
| `overlay.created` | `{id: string, caller: string}` | Each plugin watching it with `events.watch` |
| `plugin.state` | `{plugin: string, state: string, message?: string}` | Each plugin watching it with `events.watch` |

`overlay.created` is sent when an overlay is saved as new or adopted. `caller`
is who made that call, such as `agent:claude-code` or `app`. Parking branches
into a new overlay does not send it yet.

## Gates

A gate is a plugin's say in an operation on a stack: at set points the core
calls it, and it allows the operation, runs steps of its own first (such as
migrations), or refuses it. A plugin's gates contribute the core's additive
point `core.gate`, version 0.1.0, and its manifest's `gates` lists the points
they run at (`manifest.md`, "Gates"):

```json
{
  "contributes": [{ "point": "core.gate", "version": "^0.1.0" }],
  "gates": [{ "point": "swap.beforeSwitch", "timeout": 300, "before": ["deploy-checks"] }]
}
```

| Point | When | Services |
| --- | --- | --- |
| `stack.beforeUp` | Before the stack starts | Every service |
| `stack.afterUp` | After it started | Every service |
| `overlay.beforeActivate` | Before an overlay's services are recreated | Those it recreates |
| `overlay.afterActivate` | After the overlay is active | Those it recreated |
| `swap.started` | A swap strategy started new containers beside the old ones | The service it swaps |
| `swap.healthy` | The new containers are healthy | As above |
| `swap.beforeSwitch` | Before traffic moves to the new containers | As above |
| `swap.afterSwitch` | After it moved | As above |
| `swap.stopped` | The old containers are stopped | As above |

The `swap.*` points are reported by the stack's swap strategy as it replaces a
service's containers.

### The call

```ts
type GateRequest = {
  point: string;
  stack: { id: string; name: string };
  services: string[];
  job: string; // the operation's running job
};

type GateResult = {
  outcome: "allowed" | "ran" | "refused"; // "ran": allowed after running its own steps
  reason?: string; // why it refused, shown to the user
};
```

| Call | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `core.gate.Run` | `request: GateRequest` | `GateResult` | Any error refuses, with the error as the reason |

- **Output.** A gate writes its output into the operation's job with
  `jobs.log(request.job, line)`, as it runs. The core adds a line before each
  gate, naming it, and one with its outcome.
- **Timeout.** Each gate has the manifest's `timeout`, in seconds, or 10
  minutes. A gate that has not answered by then refuses, and the core cancels
  its request.
- **Order.** The gates at a point run one at a time. Each runs after the
  plugins its `after` names and before those its `before` names, where they
  have a gate at the same point; others, and any whose declarations form a
  loop, run in plugin ID order. The user can set the order per stack in
  Settings: the gates the user ordered run first, in that order, then any
  others as declared. Settings shows the final order.
- **Refusal.** A refusal, error or timeout stops the operation, and no later
  gate runs. At a `before` point nothing has changed yet, so the stack stays
  as it was. At an `after` point the change is already made and stays; the
  operation's job fails with the reason. At a `swap.*` point the strategy
  stops the swap.

## Swap strategies

A swap strategy replaces a service's containers when the stack starts, in place
of the core's own `recreate`, which stops the old containers and then starts
new ones, as `docker compose up` does. A strategy plugin contributes the
core's exclusive point `core.swapStrategy`, version 0.1.0, and names its
strategy in its manifest's `strategy` (`manifest.md`, "Strategy"):

```json
{
  "capabilities": ["compose"],
  "contributes": [{ "point": "core.swapStrategy", "version": "^0.1.0" }],
  "strategy": { "name": "Blue-green", "requires": { "healthcheck": true, "label": "traefik.enable" } }
}
```

- **Picking.** The user picks a strategy per service in the stack's settings;
  a service with none is recreated. The core keeps these picks itself, so
  `points.contributors` and the workspace's picks in Settings take no part. A
  strategy is offered for a service only when the service's Compose
  configuration has what its `requires` lists, and the picker says what is
  missing otherwise.
- **When it runs.** Each time the stack starts, after the `stack.beforeUp`
  gates, the core calls the strategy of each service that has one and has
  containers, one service at a time, then runs `docker compose up` for the
  stack, which leaves the swapped services as they are. A service with no
  containers starts as usual.
- **When it cannot run.** If a picked strategy's plugin is not running or does
  not support version 0.1.0 of the point, starting the stack asks the user
  whether to recreate the service instead, unless the stack is set to fall
  back to recreate without asking. Nothing changes before the user answers.

### The call

```ts
type SwapRequest = {
  stack: { id: string; name: string };
  service: string;
  job: string; // the operation's running job
};
```

| Call | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `core.swapStrategy.Swap` | `request: SwapRequest` | `null` | Any error stops the stack's start, with the error as the reason |

The strategy swaps the service with the Compose primitives and reports each
phase with `swap.report` as it reaches it (see "Gates"). It may leave out a
phase that has no meaning for it. The phases follow the order traffic moves
in, which depends on the proxy: one that sends traffic to a container as soon
as it is healthy, such as Traefik with its Docker provider, moves it when the
new containers become healthy, so a strategy behind it reports
`swap.beforeSwitch` before it starts them, and `swap.afterSwitch` once they
are healthy.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `swap.report` | `job: string, point: string` | `null` | 1 with the gate's reason when a gate at the point refuses, or when `point` is not a `swap.*` point; 3 when the caller is not swapping a service in the job |

`swap.report` is in the base set. The core runs the gates at the point for the
service and answers once they have all allowed it. On a refusal the strategy
stops the swap, puts the service back as it was where it can (such as
stopping the new containers before `swap.afterSwitch`), and fails its `Swap`
call.

## Not in this version

These are planned and come with the task that first needs them, as additions:

- Plugins receiving other plugins' events.
