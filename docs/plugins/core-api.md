# Core API

Version: 0.1.4

[Plugin development guide](README.md)

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used.

The methods and events a plugin's server part may use. They are a curated set,
separate from the app's own services: plugins never reach `internal/server`
types, and the app's services can change without breaking plugins. Versions
follow the [protocol rules](protocol.md#versions). The
[signature file](../../internal/coreapi/testdata/core-api.golden)
holds the shape of this version.

## Conventions

- Methods are `<namespace>.<method>` and take their arguments as a JSON array,
  in the order listed. A `?` marks an argument that may be `null`.
- Types are written as TypeScript, describing the JSON. Times are RFC 3339
  strings.
- Error codes are the protocol's ([Errors](protocol.md#errors)). A method that fails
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
interrupts their work, whether the app, the menu bar or a desktop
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
| `stacks.tagImages` | `stackId: string, images: {[service: string]: string}, tag: string, job: string` | `null` | 1 when an overlay is active, another operation holds the stack, a service is not one the stack builds, an image does not exist, or the job is not running |

- `stacks.buildInJob` and `stacks.upInJob` have the suffix because `stacks.build`
  and `stacks.up` are the methods behind the `stack_build` and `stack_up` tools
  ("Tools", below), which start a job of their own and return at once. A
  plugin that drives a rollout needs the work in its own job instead: the swap
  strategy's phases and the gates' output go to the job the start runs in, so
  a start in a second job would split the rollout's log and its phases.
- `stacks.checkout` fetches `origin`, where there is one, in each repo the
  stack's services come from. It resolves `ref` in every repo before detaching
  any checkout. The ref can be anything Git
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

Base set. Calls for the owner of an extension point ([Extension points](manifest.md#extension-points)); a plugin may make them only for points its manifest defines, and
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

### Log sources

A plugin with timestamped data can contribute to `core.logSource` version
`0.1.0`. This additive server extension point is independent of the reader and
storage engine. Producers need no dependency on a viewer, no read capability
and no background sender. With no reader, the host makes no requests.

Declare `"contributes": [{"point":"core.logSource","version":"^0.1.0"}]`
and register a read-only handler with the [Go SDK](../../pkg/pluginsdk/logging.go).
Other languages serve `core.logSource.Entries` with one positional argument.
For example, a plugin that already tracks build history can expose it like this.

```go
p.ProvideLogs(func(ctx context.Context, q logging.Request) ([]logging.Entry, error) {
    builds, err := history.Recent(ctx, q.Stack, q.Start, q.End, q.Limit)
    if err != nil {
        return nil, err
    }
    var entries []logging.Entry
    for _, b := range builds {
        entries = append(entries, logging.Entry{
            Time: b.FinishedAt, Message: b.Summary, Marker: "Build",
            Fields: map[string]string{"revision": b.Commit},
        })
    }
    return entries, nil
})
```

- The [wire types](../../pkg/pluginsdk/logging/protocol.go) use RFC 3339
  timestamps. Scope reads to the current workspace and requested stack.
  Return the newest records within the inclusive window, up to `limit`.
  A nonempty `marker` labels a timeline event that survives text and severity
  filters. Pick one short, stable display name per type (up to 80 UTF-8 bytes),
  such as `"Build"` or `"Cache flush"`. Put the outcome and other details in
  `message`, so readers can group related events without parsing messages.
  Leave `marker` empty or omit it for a searchable line.
  If the optional `markersOnly` flag is true, skip ordinary lines **before**
  applying the limit. Event pickers can then find changes in a busy stream.
  Omit `service` for a stack-wide event. Levels are `trace`, `debug`, `info`
  (default), `warn`, `error` and `fatal`.
- To associate a code change with later records, include one field named
  `commit.<repo>` per applied revision on the marker, for example
  `"commit.api": "a37d891"`. Reserve those keys for changes that took
  effect. An unsuccessful attempt can use `attempt.<repo>` instead. Readers
  can then show the latest known revision without interpreting plugin-specific
  statuses.
- Share only data safe for workspace viewers. Omit credentials, environment,
  raw command output and private error details. The host overwrites `source`
  with the registered plugin ID and redacts common credential patterns.
  Keep labels, messages and fields within 16 KiB per entry and at most 64 fields.
- Readers declare `logReader` and use core API `^0.1.4`. Call
  `logging.scope(stack)` for the saved stack ID and Compose project.
  `logging.entries({stack, start, end, limit, markersOnly?})` returns `entries` newest first,
  optional `unavailable` source IDs and a `truncated` flag. The SDK provides
  `Core.LogScope` and `Core.LogEntries`. The host rejects unknown stacks,
  windows over seven days and limits outside 1–100 per source.
- The host calls compatible, running contributors concurrently with a two
  second deadline and returns at most 500 records. A failing contributor
  does not hide successful results. Neither search text nor backend
  credentials are sent to producers. Never call `logging.entries` recursively
  from a source handler.

### Plugins

Base set. What the plugin's dependencies and features are doing
([Features](manifest.md#features)), for a plugin that works with or without its
optional dependencies. Both answer once the plugin is ready.

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `plugins.state` | `ids: string[]` | `PluginState[]` | 3 when an ID is not in the caller's `dependencies` |
| `plugins.features` | none | `Feature[]` | — |

- `plugins.state` returns the state of each plugin named, in order, as the
  `plugin.state` event gives it. One that is not installed or not enabled is
  `stopped`, with `message` `"not installed"` or `"disabled"`.
- `plugins.features` returns the caller's own features, in manifest order. A
  feature is available while every plugin it needs is installed, enabled and
  running, at a version in each range it and the dependency give; otherwise
  `missing` says which are not, and why. The core also sends them as
  `plugin.features` when the plugin becomes ready and whenever availability
  or the reasons for a missing dependency change.
- A method of a feature that is off still reaches the plugin, which returns
  error 5, unavailable, with `data.plugin` the plugin it is missing
  ([Errors](protocol.md#errors)).

```ts
type PluginState = { plugin: string; state: "starting" | "running" | "crashed" | "stopped" | "incompatible"; message?: string };
type Feature = {
  id: string;
  label: string;
  description: string;
  available: boolean;
  // Reason is "not installed", "disabled", "stopped", or a version: "version ^0.2.0 needed, 0.1.0 installed".
  missing: { plugin: string; reason: string }[];
};
```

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
  forwarding plugin's settings, `viewers`, `operators` and `admins`, each an
  array of user names. A user in none of them may call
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
- The web plugin checks the current role before sending each browser event.
  Viewers and operators receive job, workspace, stats and plugin state updates,
  deploy progress and MCP activity. Sign-in codes, approval prompts and new
  plugin events are admin-only until their payloads have been reviewed.
- With the web plugin's `dashboardOnly` setting on, every role, an admin's
  too, may call only what the dashboard draws, and the core, like the plugin,
  refuses the rest with code 3. That is `ServerService.Permissions`,
  `PluginService.List`, `Bundle` and `Chunk` (for the forwarding plugin's own
  UI and that of plugins with a `dashboard.card` placement), `StatsService.Snapshot` and
  `Watch`, the dashboard reads of "Dashboard data" below (`StatsService.History`,
  `Health`, `Attention`, `DiskUsage`, `Endpoints`, `Running` and
  `StacksOverview`, and `ActivityService.Recent`), `JobService.List`, and the
  `readOnly` methods of enabled plugins that have a `dashboard.card`
  placement, excluding methods marked `excludeFromDashboard`. A private card, one that shows
  what may be confidential (`webaccess.PrivateCards`, such as the git
  plugin's pull requests), is left out, from `PluginService.List` too, until
  an admin turns on the web plugin's setting for it
  (`dashboardPullRequests`); then only the methods its entry lists are
  allowed. A user with no role still may call nothing. `ServerService.Permissions` lists exactly these, so a card's
  `can()` hides its actions. The plugin sends the browser only the
  `stats.sample`, `job:update`, `deploy.phase` and `activity.item` events. The
  list is in `internal/webaccess/dashboard.go`, shared by the plugin and the
  core. The setting applies to the next call, with no restart, and the desktop
  app, which does not go through the web plugin, is not affected. The dashboard
  excludes logs and job output. The [dashboard access specs](../../internal/server/dashboard_only_test.go)
  check the allowed methods for each role.

### Dashboard data

The server samples in the background, whether or not anything watches, and the
dashboard reads what it found. These are the server's own services (called as
`StatsService.History(...)`, with positional arguments, over the app's
connection or the web plugin's), not plugin methods; they are listed here
because the dashboard and plugin cards read them through the
[UI SDK hooks](ui-sdk.md#the-sdk). All of them only read, are in the read role and on the
dashboard-only allow list, and answer from what the server holds: none runs
docker when called. None returns an environment, a token, a file's content, a
log, or a job's output or arguments; `internal/server/monitor_test.go` plants
a secret in each place one could come from and checks that none of these
payloads holds it. An argument can only choose a stack, a window or a number
of items, and the server bounds each; none names a file or a service's log.
Lists are never `null`.

#### Sampling

| What | Every | Kept |
| --- | --- | --- |
| Host CPU, memory and disk, and the active stack's containers (`docker ps`, then `inspect` and `stats` while it has containers) | 10 s (`HistoryInterval`), always, from when the server starts | 24 hours in memory: every sample for 2 hours, then one a minute; at most 720 + 1440 entries and 64 containers per entry, about 2 MB. Lost when the server restarts |
| The stack's services as Compose resolves them, for the services it defines and its endpoints, while it has containers. This runs the stack's compose hook | not on a timer: when the stack, its active overlay or run, its compose files (size and time) or its hook change, when `config:changed` is sent, and when containers appear for a stack whose reading failed or was never made. The checks for a change run nothing and are made every 15 s | the latest |
| HTTP probes of the endpoints, while a container runs | 30 s (`ProbeInterval`), 5 s timeout | 2880 probes of each, a day; at most 24 endpoints |
| Docker's disk use (`docker system df`) | 10 min (`DiskInterval`) | the latest |
| Activity | as it happens | the last 500 items |

The 5 second `stats.sample` stream of "Stats" is separate: it runs only while
something watches, and does not feed the history. Sampling asks docker by the
Compose project label, so it reads no Compose file, runs no hook and needs no
secret. Only the reading of the services runs the stack's hook, and only when
the row above says so, so a hook that is slow or fetches a secret runs a few
times a day, not 720.

```ts
type StatsHistory = {
  stackId: string;
  intervalSeconds: number; // the spacing of the points
  times: number[]; // Unix seconds, oldest first
  host: {
    cpuPercent: (number | null)[]; // of all CPUs
    memoryUsedBytes: (number | null)[];
    diskUsedBytes: (number | null)[]; // the filesystem holding the workspace
  };
  hostMemoryTotalBytes: number; // the latest totals
  hostDiskTotalBytes: number;
  containers: {
    service: string;
    container: string;
    cpuPercent: (number | null)[]; // of one CPU
    memoryBytes: (number | null)[];
    networkInBytes: (number | null)[]; // cumulative since the container started
    networkOutBytes: (number | null)[];
    restarts: (number | null)[];
  }[]; // sorted by service; every list has times.length values
};

type ContainerHealth = {
  service: string;
  container: string;
  state: string; // running, exited, restarting, paused, created, dead, removing
  health: "healthy" | "unhealthy" | "starting" | "none"; // none: no health check
  startedAt?: string; // when it last started: its uptime is the time since, while it runs
  finishedAt?: string; // when it last stopped; left out while it runs
  exitCode: number; // of its last exit, 0 if it has not exited
  oomKilled: boolean; // the kernel killed its last run for memory
  restarts: number; // by its restart policy
  lastRestartAt?: string; // startedAt, when restarts > 0
};

type AttentionItem = {
  id: string; // stable while the problem lasts, such as "unhealthy:dev-web-1"
  severity: "critical" | "warning" | "info"; // "info" is not used yet
  kind: string; // "unhealthy" | "restart-loop" | "oom" | "exited" | "not-running" | "starting" | "disk" | "docker-space" | "job-failed" | "deploy-failed" | "endpoint-down" | "cert-expiring" | "docker-unreachable"
  message: string; // one short sentence
  target: {
    kind: "service" | "stack" | "job" | "endpoint" | "host" | "docker";
    id?: string; // a service name, a job ID or an endpoint ID, for those kinds
  };
};

type ActivityItem = {
  id: number; // rises with each item, from 1 for each run of the server
  time: string;
  kind: string; // see below
  severity: "info" | "success" | "warning" | "error";
  message: string; // one line, at most 200 characters
  stack?: string; // the stack ID
  service?: string;
  overlay?: string; // the overlay ID
  branches?: Record<string, string>; // repo to branch at activation
  job?: string; // the job's ID
  status?: "succeeded" | "failed" | "cancelled"; // of a finished job
  count?: number; // an item that stands for several of one thing: how many
  since?: string; // and when the first was; time is then when the latest was
};

type StackOverview = {
  id: string;
  name: string;
  active: boolean;
  containers: number; // of any state
  running: number; // services with a container running
  total: number; // services it defines (the active stack) or that have a container (another)
  unhealthy: number; // containers unhealthy, restarting or dead
};

type EndpointStatus = {
  id: string; // stable: "port:<service>:<port>", "traefik:<url>" or "config:<hash of the url>"
  name: string;
  service: string; // the Compose service, "" when unknown
  source: "port" | "traefik" | "config";
  url: string; // each query value shown as "…": a configured URL may carry a token there
  expectedStatus?: number; // else any status below 500 counts as up
  checked: boolean; // false until the first probe; the fields below are then zero
  up: boolean;
  statusCode: number; // 0 when there was no answer
  latencyMs: number;
  error?: string; // why there was no answer: "timed out", "connection refused", "name not found", "connection reset", "not an https server", "request failed"
  checkedAt?: string;
  since?: string; // when it last went up or down
  consecutiveFailures: number;
  uptimePercent: number | null; // of the probes kept, up to a day; null before the first
  checks: number; // how many probes uptimePercent is of
  certExpiresAt?: string; // https: the leaf certificate's expiry, even for one that is not trusted
  recent: { time: number; up: boolean; latencyMs: number }[]; // the latest 30, oldest first
};

type EndpointsReport = {
  stackId: string;
  probing: boolean; // a container of the stack runs, so its endpoints are being probed
  endpoints: EndpointStatus[];
};

type DiskKind = { count: number; active: number; sizeBytes: number; reclaimableBytes: number };
type DiskUsage = {
  time: string; // when it was measured
  images: DiskKind;
  containers: DiskKind;
  volumes: DiskKind;
  buildCache: DiskKind;
  totalBytes: number; // the sums of the four
  reclaimableBytes: number;
};

type RunningInfo = {
  stackId: string;
  time: string;
  run: {
    kind: "main" | "overlay" | "temporary"; // the main checkouts, an overlay, or a temporary overlay
    overlay: string; // its ID, which is its name; "" for main
    returnTo: string; // a temporary overlay's run to return to: an overlay ID, "" for main
  };
  services: {
    service: string;
    image: string; // "" when none is named
    repos: { // the repos the service's code comes from (the stack's serviceRepos); [] for a service with none
      repo: string;
      overlay: string; // the overlay whose worktree runs, "" for the repo's main checkout
      branch: string; // "" when HEAD is detached
      commit: string; // short hash
      subject: string; // the commit's first line, at most 200 characters
      ahead: number; // of the branch's upstream; 0 when it has none
      behind: number; // as of the last fetch
      changed: number; // files with local changes
      error?: string; // the checkout could not be read
    }[];
  }[];
};
```

| Method | Arguments | Result | Errors |
| --- | --- | --- | --- |
| `StatsService.History` | `stackId: string, windowSeconds: number` | `StatsHistory` | 1 when the stack does not exist |
| `StatsService.Health` | `stackId: string` | `ContainerHealth[]` | 1 when the stack does not exist |
| `StatsService.Attention` | none | `AttentionItem[]` | — |
| `StatsService.DiskUsage` | none | `DiskUsage \| null` | — |
| `StatsService.Endpoints` | `stackId: string` | `EndpointsReport` | 1 when the stack does not exist |
| `StatsService.Running` | `stackId: string` | `RunningInfo` | 1 when the stack does not exist |
| `StatsService.StacksOverview` | none | `StackOverview[]` | — |
| `ActivityService.Recent` | `limit: number` | `ActivityItem[]` | — |

- An empty `stackId` is the active stack, as for `StatsService.Snapshot`.
  When there is no selection, `Snapshot` and `History` still return host
  measurements with an empty stack ID and no containers. `Health` returns
  an empty list. An explicit unknown stack ID still returns an error.
- `History`: `windowSeconds` of 0, less, or over a day is a day. A window of up
  to 2 hours is drawn from every sample, a longer one from the one-a-minute
  entries (so the last minute is averaged into one point). There are at most
  240 points: samples within a point are averaged, except the counters (network
  and restarts), which are the latest. Containers appear only for the times the
  stack was the active one, and `null` marks where one was not running; the
  host is recorded for every sample. A server that has just started has little
  history.
- `Health` is as of the last sample, at most 10 s old. For a stack other than
  the active one it has only `state` and `health`, as `docker ps` shows them,
  and the other fields are zero.
- `Attention` is computed from the same samples, the jobs and the endpoints,
  most severe first (then by `id`). The rules: a container `unhealthy`
  (critical); `restarting`, or 3 restarts with the last start under 10 minutes
  ago (critical, `restart-loop`); killed for memory (critical if it is down,
  warning if it started again); `exited` with a non-zero code, or `dead`
  (critical), or `paused` (warning); a health check still `starting` after 5
  minutes (warning); a service the stack defines with no container, while others
  have one (warning, `not-running`); the host disk at 90% (warning) or 95%
  (critical); Docker able to free 20 GB or more (warning, `docker-space`); the
  most recently finished job failed within a day (warning, or critical for a
  rollout or rollback); an endpoint whose last 2 probes failed, while a
  container runs (critical); a certificate that expires within 14 days
  (warning) or 3 days or has expired (critical); Docker unreachable (critical).
  A stack with no container at all is stopped, which is not a problem. A card
  opens `target` as the kind says: a `service` by `id`, a `job` by its ID, an
  `endpoint` by its ID in `Endpoints`, `host` for the host card and `docker` for
  the disk card.
- `Endpoints` are those found for the active stack, each listed once: the
  published TCP ports of its services (as `http://127.0.0.1:<port>/`, `https`
  for container ports 443 and 8443), except ports of well-known databases and
  brokers; and the `Host(...)` and `PathPrefix(...)` of its services'
  `traefik.http.routers.<name>.rule` labels (`https` when the router has `tls`
  or a `websecure` entrypoint); then the stack's own list, below. This
  discovery is on unless the stack sets `endpointsOnly`, which probes only its
  own list. Another stack has none. A compose file may come from a repo's
  branch, so what discovery finds is held back from a few places: it never
  probes a link-local address (`169.254.0.0/16`, `fe80::/10`), a cloud's
  metadata service (`169.254.169.254`, `100.100.100.200`, `192.0.0.192`,
  `fd00:ec2::254`, or a name such as `metadata.google.internal`) or an
  unspecified address (`0.0.0.0`, `::`). Such a port or rule is left out, and a
  name is also checked on each address it resolves to, when the connection is
  made, so a name that changes its answer cannot get past it (the probe says
  "address not allowed"). Loopback and private addresses are allowed, since a
  published port is probed on the host's loopback. An endpoint in the stack's
  own list, set by an admin, is not held back from any address. A probe is a
  `GET` with a 5 s timeout, no cookies, no `Authorization` or other header of
  the user's, and no proxy; it follows up to 3 redirects, to the same host only,
  and a redirect elsewhere, or to a URL that carries a user name or password, is
  the answer. A certificate that is not trusted does not fail the
  probe. A status below 500 is up, or exactly `expectedStatus` when it is set.
- `Running`: the core knows the run, the repos, their branch and HEAD, and how
  far each is from its upstream (as of the last fetch). It does **not** know
  what the deploy plugin deployed: a card gets that from the plugin, by calling
  `deploy.Status(stackId)` (a `readOnly` method, which the dashboard-only mode
  allows for a plugin with a card) and reading `current.ref` and
  `current.commits`, the commit of each repo by name, to compare with `commit`
  (a hash prefix of it) here. The answer is kept 30 s for each stack, so asking for one stack after another does not run git again.
- `ActivityService.Recent`: newest first, up to the last 500 items; a `limit` of
  0 or less is 50, and over 200 is 200. Each new item is also sent as the
  `activity.item` event, with the item as its data, to apps and, through the
  web plugin, to browsers, including dashboard-only ones. An item the server
  changes is sent again with the same `id`, and a client replaces the one it
  holds: restarts of one container that follow each other within 10 minutes
  (`RestartQuiet`) are one `container.restarted` item whose `count` rises, whose
  `message` says "web restarted 12 times", whose `since` is the first and whose
  `time` the latest restart, so a restart loop is one line, not the whole log. A
  restart after 10 quiet minutes, or of a container made again, is a new item. The log is in memory
  and starts empty with the server. Kinds: `job.started`, `job.finished`
  (`status` says how), `deploy.started`, `deploy.finished`, `rollback.started`,
  `rollback.finished` (the jobs titled "roll out ..." and "roll back ...", which
  the deploy plugin starts), `container.restarted`, `container.oom`,
  `container.exited`, `container.unhealthy`, `container.healthy`,
  `overlay.switched`, `overlay.temporary.started`, `overlay.temporary.ended` (its
  message says so when it also switched the stack back, and to what),
  `stack.switched`, `docker.unreachable` and `docker.reachable`. A job that only
  follows a log (titled "logs ...") is left out. A deploy that is not a job of
  that title has no item: the hook is `activity.Log.Add` in
  `internal/activity`, for the core; plugins have no method for it yet.

A stack's settings gain an optional list of endpoints, set with
`SettingsService.SaveStack` (the stack form's Endpoints section edits it and sends it only once
edited; leaving it out keeps the current list, and an empty list clears it):

```ts
type Stack = {
  // ...
  endpoints?: { url: string; name?: string; expectedStatus?: number }[]; // at most 24
  endpointsOnly?: boolean; // probe only these, not those found in the compose files
};
```

A `url` is `http` or `https`, with a host, no user name or password and no
fragment, and `expectedStatus` is from 100 to 599; saving refuses others. An
entry whose `url` is one that was found sets that endpoint's name and expected
status instead of adding another.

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
| `repos.status` | `repo_status` | `{repo}` | Branch, upstream, ahead and behind, changed and conflicted counts, and worktrees |
| `repos.branches` | `repo_branches` | `{repo}` | `Branch[]` |
| `repos.overview` | `repo_overview` | `{}` | `RepoOverview[]` |
| `repos.compare` | `repo_compare` | `{repo, head, base?}` | `Comparison` |
| `repos.checkMerge` | `repo_check_merge` | `{repo, head, base?}` | `{repo, base, head, clean, conflicts: string[]}` |
| `repos.stashes` | `repo_stashes` | `{repo}` | `Stash[]` |
| `repos.commitPushed` | `repo_commit_pushed` | `{repo, commit}` | `{repo, commit, pushed}` |
| `repos.dependencies` | `repo_dependencies` | `{repo, stack?}` | `{repo, services, relatedRepos, basis}` |
| `repos.fetch` | `repo_fetch` | `{repo}` | `StartedJob` |
| `repos.fetchAll` | `repo_fetch_all` | `{}` | `StartedJob` |
| `repos.fetchPullRequest` | `repo_fetch_pull_request` | `{repo, number}` | `StartedJob` |
| `repos.checkpoint` | `repo_checkpoint` | `{repo}` | `StartedJob` |
| `repos.createBranch` | `repo_create_branch` | `{branch, repos: string[], base?}` | `StartedJob` |
| `repos.update` | `repo_update` | `{repo, stash?}` | `StartedJob` |
| `repos.updateAll` | `repo_update_all` | `{}` | `StartedJob` |
| `repos.push` | `repo_push` | `{repo, branch, forceWithLease?, expectedTip?}` | `StartedJob` |
| `repos.deleteBranches` | `repo_delete_branches` | `{branches: {repo, branch, expectedTip?, discardUnpushed?}[]}` | `StartedJob` |
| `repos.dropStashes` | `repo_drop_stashes` | `{stashes: {repo, hash}[]}` | `StartedJob` |
| `repos.pruneWorktrees` | `repo_prune_worktrees` | `{repos: string[]}` | `StartedJob` |
| `overlays.list` | `overlay_list` | `{}` | The overlays, which is active, and their worktrees |
| `overlays.examples` | `overlay_examples` | `{}` | `{id, repos, envNames}[]` |
| `overlays.preview` | `overlay_preview` | `{id}` | What activating it would rebuild, add or recreate |
| `overlays.changes` | `overlay_changes` | `{id, repo}` | `{overlay, repo, path, status, diffStat}` |
| `overlays.unpushed` | `overlay_unpushed` | `{id}` | `{overlay, repos: {repo, branch, tip, unpushed, ahead}[]}` |
| `overlays.sync` | `overlay_sync` | `{id, strategy?}` | `StartedJob` |
| `overlays.create` | `overlay_create` | `{id, name?, repos: {repo, branch, pre?, post?}[], env?, update?}` | `{id, repos, activated}` |
| `overlays.setBranch` | `overlay_set_branch` | `{id, repo, branch}` | `StartedJob` |
| `overlays.activate` | `overlay_activate` | `{id}` | `StartedJob` |
| `overlays.deactivate` | `overlay_deactivate` | `{}` | `StartedJob` |
| `overlays.restorePrevious` | `overlay_restore_previous` | `{}` | `StartedJob` |
| `overlays.startTemporary` | `temporary_overlay_start` | `{name?, repos: {repo, branch, pre?, post?}[], env?}` | `StartedJob` and the overlay's `id` |
| `overlays.endTemporary` | `temporary_overlay_end` | `{id?}` | `StartedJob` |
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

#### Git

The `repos.*` methods, with `overlays.unpushed` and `overlays.sync`, are the
workspace's one Git layer: a plugin asks the core rather than running `git` in
the workspace's repos. They run the server's `git`, with its credentials, and
never prompt.

- A repo is a folder directly under the workspace root, named as
  `workspace.describe` lists it. Refs are anything `git` accepts, such as a
  branch, `origin/main` or a commit hash. Remote state is only as new as the
  last fetch or push.
- `base` left out means the repo's default branch: origin's (`origin/main`),
  which a merged pull request reaches first, or the local one when the repo
  has no origin. Methods that need one fail when the repo has no default
  branch.
- `repos.overview` reads every repo and worktree a few at a time. It keeps its
  result for 5 seconds, unless a job ends in that time.
- Since 0.1.1, `repos.status` and each checkout in `repos.overview` include
  `upstream`, such as `origin/main`. An empty string means no tracking branch
  is configured. `repos.status` also includes `upstreamGone`, which is true
  when Git can no longer find the tracked branch. In either case, zero
  ahead and behind counts do not establish that the checkout is current.
- `repos.compare` lists the commits on `head` that are not on `base`, newest
  first and at most 200 (`totalCommits` counts them all), and the files `head`
  changes since its merge base with `base`, as a pull request would show them.
  For the commits a deploy will ship, pass the deployed commit as `base` and
  the candidate as `head`.
- `repos.checkMerge` merges the two in memory with `git merge-tree
  --write-tree`, and changes nothing. A rebase replays commits one at a time,
  so it can still stop where this check found no conflict (see
  `overlays.sync`).
- `repos.commitPushed` is true when a branch of origin has the commit.
  `overlays.unpushed` counts, in each worktree the overlay has, the commits on
  no branch of origin. A repo without an origin counts every commit.
  The result names the branch currently checked out, or `""` for detached HEAD.
  Both counts use the reported local commit `tip`. For an existing destination
  branch, `ahead` counts commits missing from that specific branch on origin.
  Without a destination branch, `ahead` equals `unpushed`.
- `repos.createBranch` creates `branch` in every repo in `repos`, from `base`
  or each repo's default branch, without checking it out and with no upstream
  until it is pushed. It refuses before starting when any repo already has
  the branch or lacks the base, and if creating one fails the job removes
  those it made, so it creates all or none.
- `repos.fetchAll` fetches every repo with an origin, two at a time, and
  carries on past failures. `repos.updateAll` fast-forwards the main checkout
  of every repo `repos.update` would, without stashing, and logs why it left
  out the others; it refuses when there are none.
- `repos.fetchPullRequest` fetches GitHub's `refs/pull/<number>/head`, from a
  fork too, into the local branch `pr/<number>`. An existing branch must
  be free to fast-forward. Rename it to keep any local commits before retrying.
- `repos.push` pushes the local branch to the same name on origin and makes
  that its upstream. Send the reviewed local `tip` as `expectedTip` so the job
  refuses a changed branch before pushing. With `forceWithLease` it may replace what origin has,
  as a rebased branch needs: git's `--force-with-lease --force-if-includes`,
  which refuses when origin has a commit this repo never had, even after a
  background fetch saw it. Nothing pushes on its own: `overlays.sync` never
  does.
- `repos.deleteBranches` deletes local branches only. When a user reviews the
  list, send each local branch’s `tip` back as `expectedTip`. Before starting
  the job, the server refuses the whole batch if a tip has changed, a branch
  is checked out anywhere (including missing worktrees), or a branch has
  unpushed commits without `discardUnpushed`. The job rechecks each tip before
  deletion. A failure during the job does not undo earlier deletions.
- `repos.dropStashes` names stashes by `hash`, which stays the same while
  `stash@{n}` positions shift.
- `repos.pruneWorktrees` removes git's records of the worktrees whose folders
  are gone. Offer pruning for `missing` checkouts in `RepoOverview` only when
  `locked` is false or absent. Git keeps locked worktrees on offline drives.
- `overlays.sync` rebases (`strategy` `rebase`, the default, which rewrites the
  branches' commits) or merges (`merge`) each of the overlay's branches onto
  its repo's default branch, in the overlay's worktrees. Repos on the default
  branch itself are left alone. It refuses before starting when a worktree is
  missing, on another branch or has uncommitted changes, and, after checking
  every repo as `repos.checkMerge` does, when any would conflict, so nothing
  changes. If a rebase or merge still stops, it is undone and the job stops;
  repos synced before it stay synced.
- `repos.createBranch`, `repos.updateAll`, `repos.deleteBranches`,
  `repos.dropStashes`, `repos.pruneWorktrees` and `overlays.sync` take the lock overlay switches and
  worktree changes take, so they refuse while one of those runs, and the
  other way round. Fetches and pushes change no checkout and do not.
- Times are Unix seconds, as in `repos.status`.

```ts
type Branch = {
  name: string;
  remote: boolean; // only on origin
  snapshot?: boolean; // the default branch, which an overlay uses without claiming it
  updated: number; // the latest commit's time
  checkedOutIn: Worktree[];
  // Local branches only:
  tip?: string; // full local commit hash to pass back as expectedTip
  upstream?: string; // the tracked ref, such as refs/remotes/origin/x
  ahead?: number;
  behind?: number;
  upstreamGone?: boolean; // its upstream was deleted on origin
  merged?: boolean; // every commit is on the default branch; never the default branch itself
};

type Worktree = { path: string; branch: string; missing: boolean; locked?: boolean; main: boolean; overlay?: string };

type RepoOverview = {
  name: string;
  path: string;
  defaultBranch: string; // "" when there is none
  origin: string; // origin's URL without a user name or password; "" when there is none
  fetchedAt: number; // 0 when never fetched
  stashes: number; // shared by all its worktrees
  checkouts: CheckoutStatus[]; // the main checkout, then each worktree
  error?: string;
};

type CheckoutStatus = {
  path: string;
  main: boolean;
  missing: boolean; // the folder is gone; its state is left out
  locked?: boolean; // Git keeps this worktree registered when the folder is missing
  overlay?: string; // the overlay that manages the worktree
  branch: string; // "" when detached
  upstream: string; // "" when no tracking branch is configured
  ahead: number;
  behind: number;
  conflicted: number;
  changed: number; // uncommitted and untracked files
  upstreamGone: boolean;
  lastCommit?: Commit;
  error?: string;
};

type Commit = { hash: string; subject: string; author: string; time: number };

type Comparison = {
  base: string;
  head: string;
  commits: Commit[];
  totalCommits: number;
  files: { path: string; oldPath?: string; insertions: number; deletions: number; binary?: boolean }[];
  insertions: number;
  deletions: number;
};

type Stash = { hash: string; ref: string; message: string; time: number };
```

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
  `mcp.tools` (manifest.md), each with its `askFirst` default filled in,
  leaving out those whose `feature` is off. The core's own tools come from
  `tools.list`. A plugin offering both reads both again whenever it receives
  the `plugin.state` event (`events.watch`), which also comes before any
  feature turns on or off, and tells its clients when the list changed.
- `tools.approve` asks the user to allow `client`'s call of `tool` in the way
  `approvals.request` does, with the agent named as the client.
  Include every target in the summary and remove secrets before sending it.
  It returns `false` when the user declines, the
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
  feature?: string;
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
| `plugin.features` | `Feature[]` (see "Plugins") | A plugin with features, on startup and on changes to availability or missing dependencies |

`overlay.created` is sent when an overlay is saved as new or adopted. `caller`
is who made that call, such as `agent:claude-code` or `app`. Parking branches
into a new overlay does not send it yet.

## Gates

A gate is a plugin's say in an operation on a stack: at set points the core
calls it, and it allows the operation, runs steps of its own first (such as
migrations), or refuses it. A plugin's gates contribute the core's additive
point `core.gate`, version 0.1.0, and its manifest's `gates` lists the points
they run at ([Gates](manifest.md#gates)):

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
| `overlay.beforeActivate` | Before an overlay's services are recreated: by activating it, or by going back to the main checkouts, which recreates those of the overlay that was running | Those it recreates |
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
strategy in its manifest's `strategy` ([Strategy](manifest.md#strategy)):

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
