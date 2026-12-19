# UI SDK

Version: 0.1.1

[Plugin development guide](README.md)

Deprecation: a deprecated method, argument, event, field or prop keeps working
for at least one minor release after the one that deprecates it, and logs a
warning each time it is used.

Use the [slots reference](#slots) to choose where a component appears and
[the SDK](#the-sdk) to call methods, handle events and use host UI. See the
[versioning rules](protocol.md#versions) and
[exported types](../../frontend/src/sdk/ui-sdk.golden.d.ts).

## Loading

The app fetches a plugin's bundle from the server it is connected to and serves
each chunk at a stable URL, `/plugins/<id>/<version>/<name>.js`. A placement's
`component` names a chunk whose default export is a React component. The app
preloads the module when the slot is first drawn. Once `style.css` has loaded,
it calls `import()` and passes the component the slot's props.

A bundle is the `ui/` folder of the plugin's archive: each file named by its
SHA-256, and `chunks.json`, which maps each stable name (`Badge.js`,
`style.css`) to the hash of its file. The app fetches only the files it does
not already have, checks each one's hash, and keeps them for 30 days after
their last use, or until it holds more than 200 MB.

Bundles import shared modules from fixed URLs instead of bundling their own, so
there is one React and one SDK:

| Import | URL |
| --- | --- |
| `react` | `/sdk/react.js` |
| `react-dom` | `/sdk/react-dom.js` |
| `react/jsx-runtime` | `/sdk/react-jsx-runtime.js` |
| `@stack-orchestrator/ui-sdk` | `/sdk/ui-sdk.js` |
| Bandstand components | `/sdk/bandstand/<name>.js` |

Plugins import UI components only from `/sdk/bandstand/`, never from the app.
`<name>` is the component's file name in Bandstand's registry, such as
`/sdk/bandstand/button.js`. Plugins do not import `react-dom`: dialogs open
with `openDialog`.

### Building a bundle

Run `npm ci` at the repository root and `npm run build -w plugins/hello`
to build the example. Copy the [Hello Vite config](../../plugins/hello/ui/vite.config.js)
for a new plugin. It passes `manifest.ui.placements` to
[pluginBuild](../../plugins/ui/plugin-vite.mjs) from `@stack-orchestrator/plugin-ui/vite`,
which uses `src/<component>.jsx`
for each named component, keeps exports and filenames stable, and resolves
shared modules to the host's URLs.

The plugin's build runs `vite build ui && plugin-chunks` from the plugin directory.
The [plugin-chunks command](../../plugins/ui/plugin-chunks.mjs) and Vite helper
ship in the same package. [Standalone builds](README.md#build-outside-this-repository)
can install it from an npm tarball.
It reads the plugin ID from `plugin.json`, scopes the CSS and writes the hashed
bundle and `chunks.json` to `ui/dist`. Running Vite alone leaves the bundle
unpackaged.

## Styles

Each placement renders inside a container with `data-plugin="<id>"`, and so do
the plugin's dialogs. The bundle's CSS applies only inside its own containers.
`plugin-chunks` joins the build's CSS into `style.css` and prefixes every
selector with `:where([data-plugin="<id>"])`, which adds no specificity, so the
plugin's utilities rank with the app's own. Content a plugin passes to other
popups, such as a Bandstand combobox's list, renders outside its containers and
gets only Bandstand's own styles.

Bundles ship Tailwind utilities only, with no preflight and no theme: colours,
radii and fonts come from the CSS variables of Bandstand's theme, and those
variable names are part of this contract. A bundle's Tailwind entry:

```css
@import "tailwindcss/theme.css" theme(reference inline);
@import "tailwindcss/utilities.css" layer(utilities) source("./src");
@custom-variant dark (&:where(.dark, .dark *));
@theme inline reference {
  --color-primary: var(--primary);
  /* …each Bandstand token the plugin uses */
}
```

`theme(reference inline)` writes Tailwind's own values into the utilities, since
the app defines only the theme variables it uses itself.

## Slots

A slot draws every placement for it, sorted by `order` and then by plugin ID,
after the app's own content. Each placement has its own error boundary, which
shows an inline error with the placement's `label` instead of breaking the
screen. Placements whose `hosts` leave out the current host, or that `require` a
capability the host lacks, are not drawn.

```ts
type Annotations = Record<string, unknown>; // keyed "<plugin id>.<name>"

type RepoItem = {
  name: string;
  path: string;
  branch: string; // "" when detached
  ahead: number;
  behind: number;
  changed: number; // files with local changes
  conflicted: number;
};
type WorktreeItem = { repo: string; branch: string; path: string };
type OverlayItem = {
  id: string;
  active: boolean;
  repos: { repo: string; branch: string }[];
  annotations: Annotations;
};
type ServiceItem = { stackId: string; name: string };
// What an overlay.source placement picks: repos and branches, and a name to suggest.
type OverlaySource = { name?: string; repos: { repo: string; branch: string }[] };
type StackItem = { id: string; name: string; active: boolean };
type SavedServer = {
  id: string; // "" for a server not yet saved
  transport: string; // the plugin ID of the transport that reaches it
  label?: string; // shown in the server picker
  settings?: unknown; // the transport's own
};
```

| Slot | Kind | Props | Notes |
| --- | --- | --- | --- |
| `repos.actions` | Additive | `{}` | Actions for all repos, in the Repos panel's header |
| `repo.actions` | Additive, per item | `{ repo: RepoItem }` | |
| `worktree.actions` | Additive, per item | `{ worktree: WorktreeItem }` | |
| `overlay.actions` | Additive, per item | `{ overlay: OverlayItem }` | |
| `service.actions` | Additive, per item | `{ service: ServiceItem }` | |
| `service.logs` | First available | — | Routes **View logs** to the plugin’s `page` with `params.stack` and `params.service`. The first running viewer in placement order with a visible page and no warning wins. Compose logs remain available in service details and are the fallback. |
| `stack.actions` | Additive, per item | `{ stack: StackItem }` | |
| `repo.badges` | Additive, per item | `{ repo: RepoItem }` | Drawn in the repo's row, which is a button, so not interactive |
| `overlay.badges` | Additive, per item | `{ overlay: OverlayItem }` | |
| `overlay.source` | Additive | `{ onPick: (source: OverlaySource) => void }` | Another way to start a new overlay (see below) |
| `settings.category` | Additive | — | No component: adds a category, named by `label`, that `settings.section` placements can use. Its optional `icon` and `accent` ([placement options](manifest.md#ui-placements)) style its tab and its sections |
| `settings.section` | Additive, inside a category | `{}` | Drawn as a section titled by `label`, with `description` under it; with `"category": "plugin"`, drawn in the plugin's card on the Plugins page instead of its generic settings form |
| `setup.step` | Additive | `{}` | Drawn as a numbered step titled by `label`, with `description`. The app's steps have orders 100 (workspace) and 300 (stack); the `agents` plugin's is 200 |
| `nav.item` | Additive | — | No component: a navigation entry that opens the plugin's `page` placement. Its optional `icon` and `accent` ([placement options](manifest.md#ui-placements)) set the tab's icon and colour. The user can move any tab, so `order` only sets where a new one starts: after the app's own tabs, and always before Settings |
| `nav.header` | Exclusive, the user picks | `{ server: { label: string } }` | With none picked, the app draws its own header |
| `page` | Additive, routed | `{ params: Record<string, string> }` | Opened by `navigate` or a `nav.item` |
| `dashboard.card` | Additive | `{ stack: StackItem }` | A card on the dashboard (see below) |
| `background` | Additive, no visible UI | `{}` | Mounted once while the app runs, for work such as toasts on events |
| `connection.targetForm` | Additive, one per transport | `{ server: SavedServer; onChange: (server: SavedServer) => void; error?: string }` | The fields of a transport's saved server (see below) |

`dashboard.card` is a core slot, not the dashboard plugin's own, so a plugin
that adds a card names no owner in `dependencies`. The `web` plugin's
`Dashboard` page draws the cards with the SDK's `DashboardCards`, after its own.
`stack` is the active stack. A placement with `columns: 1` (the default) shares
a row with neighbouring cards. A placement with `columns: 2` gets a full row
in the app and in compact display mode. On a standard wall display it spans
two columns when space permits.

Each viewer's desktop app or browser remembers their layout locally for each
server. Keep the placement key `<plugin id>.<placement id>` stable across releases.

- **Compact** fits up to four cards per row on wide screens and puts container
  charts behind **Show container charts**. Standard spacing fits up to two cards
  per row. In either view, expand **Breakdown** for Docker usage by category.
- **Customise** hides, shows, moves and resizes cards. Drag a card or use Alt
  with an arrow key to move it. **Reset layout** restores the default cards,
  order, widths and spacing.
- **Display mode** (also `?display=1` in the URL) shows the cards full screen
  with a clock. Use **Compact** in the display header to switch between the
  large type and grid for a wall display and the dashboard's compact rows.
  The dashboard and display share the saved choice.

A card must work in the web plugin's dashboard-only mode, where a browser may
only read ([Forward](core-api.md#forward)). It may call the plugin's `readOnly`
methods, use `useStats`, `useJobs` and the hooks of the dashboard data
(`useStatsHistory`, `useHealth`, `useAttention`, `useActivity`,
`useStacksOverview`, `useEndpoints`, `useDiskUsage`, `useRunning`), and listen
for the `stats.sample`, `job:update`, `deploy.phase` and `activity.item`
events, but not read job output or any log, call other plugins' methods or the
server's other services. Hide an action behind `can("<id>.<Method>")`, which is false
there. Only a plugin with a `dashboard.card` placement gets its `readOnly`
methods allowed. Mark page-only reads `excludeFromDashboard: true` to keep them out of that allow list. A card that shows what may be confidential is listed in
`pkg/pluginsdk/webaccess/dashboard.go` as private: dashboard-only mode leaves it
out until an admin allows it in the web plugin's settings, and then allows
only the methods listed there.

`overlay.source` adds a way to choose a new overlay's repos and branches, such
as creating a branch in several repos. The New overlay and New temporary
overlay dialogs show a "Start from" button for each placement, named by its
`label`, which draws its component in the dialog, with a Back button. The
component calls `onPick` with what it chose, and the dialog fills in its repos
and branches with it (and the overlay's name, when `name` is given and none is
typed yet) for the user to check, then save or start. A component that creates
branches does so before calling `onPick`. A source whose placement names a
`method` is offered only to users who may call it, so those who cannot create
the branches never see the button.

`connection.targetForm` is how a transport plugin ([Transports](desktop-api.md#transports)) lets the user add and edit the saved servers that use it. The
placement's plugin is the transport, and its `label` names the kind of server,
such as "SSH server": the server dialog offers "Add <label>", and draws the
placement of the transport a saved server uses when the user edits it. The
component draws the server's fields, its name and its transport's settings, in
the dialog's form, and passes `onChange` the server it now describes. The
dialog keeps the Save, Back and Remove buttons, saves what `onChange` last
gave, and shows the error the transport's `IsLocal` answers with for settings
it can't use ([Transports](desktop-api.md#transports)). Only the desktop app draws it,
in its server dialog, which works with no server connected.
`error` is the message the app's last attempt to connect to this server failed
with, if it did, so the form can offer a fix, such as installing the server on
a host that has none.

The `*.actions` slots draw an `inline` placement as a button in the item's row
(the panel's header for `repos.actions`) and a `menu` placement as an item in
its ⋯ menu; the component renders the
button or menu item itself. Item slots re-render when the item or its
annotations change.

The app reads the placements as it connects to a server, so a plugin enabled
or updated since shows its new UI when the app next connects. A placement with
a `feature` ([Features](manifest.md#features)) is the exception: every slot, nav item,
page and background placement draws it only while the feature is available,
and the app adds or removes it as the feature turns on or off, without
reconnecting.

A plugin-defined slot is named `<owner>.<name>`, and its props are specified by
its owner, whose UI draws it with `PluginSlot`. A placement lists the owner in
`dependencies`. The `handoff` plugin's form draws `handoff.providerOptions`,
whose props [the handoff provider contract](../../plugins/handoff/docs/handoff-provider.md) specifies, and the
`deploy` plugin draws `deploy.rolloutPreview` in its deploy dialog and on the
Deployments page ([deploy preview](../../plugins/deploy/docs/deploy-preview.md)).

## The SDK

```ts
import type { ReactNode } from "react";

export const version: string; // "0.1.1"

// Calls a plugin method, <id>.<Method>, with positional arguments: on this
// computer when it is one of the desktop part's methods, on the server otherwise.
export function call<T = unknown>(method: string, ...args: unknown[]): Promise<T>;

// The error call rejects with; code and data as in protocol.md "Errors".
export class CallError extends Error {
  code: number;
  data?: unknown;
}

// Listens for a plugin event, <id>.<name>. Returns a function that stops listening.
export function onEvent<T = unknown>(name: string, fn: (data: T) => void): () => void;

export type Job = {
  id: string;
  title: string;
  status: "running" | "succeeded" | "failed" | "cancelled";
  startedAt: string;
  endedAt: string;
  error?: string;
};

// Follows a job, such as one a plugin method returned: its latest state and output lines.
export function useJob(id: string | null): { job?: Job; lines: string[] };
export function cancelJob(id: string): Promise<void>;

// Every job the app knows of.
export function useJobs(): Job[];

// Returns watchJob, which shows a toast when the job ends, as the app does for
// its own jobs.
export function useWatchJob(): (id: string, notice: { title: string; description: string }) => void;

type ContainerStats = {
  service: string;
  container: string;
  cpuPercent: number; // of one CPU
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
  diskUsedBytes: number;
  diskTotalBytes: number;
};
export type StatsSnapshot = {
  time: string;
  stackId: string;
  containers: ContainerStats[]; // empty when the stack is not running
  host: HostStats;
};

// The active stack's latest stats, or undefined until the first arrives. While
// the component is mounted the app asks the server for a sample every 5 seconds.
export function useStats(): StatsSnapshot | undefined;

// The hooks below read the server's own background sampling, which has
// history the moment a page opens (`core-api.md`, "Dashboard data", has what
// each field means and the server methods behind them). They fetch when
// mounted and then every few seconds, not while the page is hidden; a failed
// fetch keeps the last value, and the value is undefined until the first
// arrives. They work in dashboard-only mode. stackId is the active stack when
// left out.

// The host's and the stack's last windowSeconds (up to a day, 3600 by default)
// as columns of at most 240 points: times[i] goes with the i-th value of every
// list, and null marks a time the container was not running. Every 15 s.
export type StatsHistory = {
  stackId: string;
  intervalSeconds: number;
  times: number[]; // Unix seconds
  host: { cpuPercent: (number | null)[]; memoryUsedBytes: (number | null)[]; diskUsedBytes: (number | null)[] };
  hostMemoryTotalBytes: number;
  hostDiskTotalBytes: number;
  containers: {
    service: string;
    container: string;
    cpuPercent: (number | null)[];
    memoryBytes: (number | null)[];
    networkInBytes: (number | null)[];
    networkOutBytes: (number | null)[];
    restarts: (number | null)[];
  }[];
};
export function useStatsHistory(windowSeconds?: number, stackId?: string): StatsHistory | undefined;

// Each container's state, health check, uptime (startedAt), last exit code,
// out-of-memory kill and restarts. Every 10 s.
export type ContainerHealth = {
  service: string;
  container: string;
  state: string;
  health: "healthy" | "unhealthy" | "starting" | "none";
  startedAt?: string;
  finishedAt?: string;
  exitCode: number;
  oomKilled: boolean;
  restarts: number;
  lastRestartAt?: string;
};
export function useHealth(stackId?: string): ContainerHealth[] | undefined;

// What needs a person's attention now, most severe first, [] when all is well.
// target says what to open. Every 10 s.
export type AttentionItem = {
  id: string;
  severity: "critical" | "warning" | "info";
  kind: string;
  message: string;
  target: { kind: "service" | "stack" | "job" | "endpoint" | "host" | "docker"; id?: string };
};
export function useAttention(): AttentionItem[] | undefined;

// The newest items of the activity log, newest first, kept current by the
// activity.item event (limit is at most 200, 50 by default). The server sends
// an item again, with the same id, when it changes it (a container that keeps
// restarting is one item with a rising count): it replaces the one held.
export type ActivityItem = {
  id: number;
  time: string;
  kind: string;
  severity: "info" | "success" | "warning" | "error";
  message: string;
  stack?: string;
  service?: string;
  overlay?: string;
  branches?: Record<string, string>; // repo to branch at activation
  job?: string;
  status?: "succeeded" | "failed" | "cancelled";
  count?: number; // an item that stands for several, as a container's restarts: how many
  since?: string; // and when the first was; time is then when the latest was
};
export function useActivity(limit?: number): ActivityItem[] | undefined;

// Every stack of the workspace and how many of its services run. Every 10 s.
export type StackOverview = {
  id: string;
  name: string;
  active: boolean;
  containers: number;
  running: number;
  total: number;
  unhealthy: number;
};
export function useStacksOverview(): StackOverview[] | undefined;

// The active stack's HTTP endpoints and how they have been doing: status,
// latency, uptime over the last day and certificate expiry. Every 15 s.
export type EndpointStatus = {
  id: string;
  name: string;
  service: string;
  source: "port" | "traefik" | "config";
  url: string;
  expectedStatus?: number;
  checked: boolean;
  up: boolean;
  statusCode: number;
  latencyMs: number;
  error?: string;
  checkedAt?: string;
  since?: string;
  consecutiveFailures: number;
  uptimePercent: number | null;
  checks: number;
  certExpiresAt?: string;
  recent: { time: number; up: boolean; latencyMs: number }[];
};
export type EndpointsReport = { stackId: string; probing: boolean; endpoints: EndpointStatus[] };
export function useEndpoints(stackId?: string): EndpointsReport | undefined;

// What Docker uses on disk, and what removing the unused would free: undefined
// while loading, null until the server has measured it. Every 60 s and when a
// job ends (the server measures every 10 minutes, and after pruneDocker).
export type DiskKind = { count: number; active: number; sizeBytes: number; reclaimableBytes: number };
export type DiskUsage = {
  time: string;
  images: DiskKind;
  containers: DiskKind;
  volumes: DiskKind;
  buildCache: DiskKind;
  totalBytes: number;
  reclaimableBytes: number;
};
export function useDiskUsage(): DiskUsage | null | undefined;

// Removes what Docker keeps that nothing uses, as docker system prune --all
// does, as a job: stopped containers, unused networks, images no container
// uses and unused build cache. With volumes, also anonymous volumes no
// container uses; named volumes are kept. Admins only: can("StatsService.PruneDocker").
export function pruneDocker(volumes: boolean): Promise<Job>;

// The run the stack is on, and each service's repos with branch, commit and
// how far it is from its upstream. The deployed revision is the deploy
// plugin's: read it with call("deploy.Status", stackId) and compare its
// current.commits[repo] with commit. Every 30 s.
export type RunningRepo = {
  repo: string;
  overlay: string;
  branch: string;
  commit: string;
  subject: string;
  ahead: number;
  behind: number;
  changed: number;
  error?: string;
};
export type RunningInfo = {
  stackId: string;
  time: string;
  run: { kind: "main" | "overlay" | "temporary"; overlay: string; returnTo: string };
  services: { service: string; image: string; repos: RunningRepo[] }[];
};
export function useRunning(stackId?: string): RunningInfo | undefined;

// Draws the dashboard's cards in the viewer's layout, with Compact, Customise
// and Display mode. The page's own `cards` come before the dashboard.card
// placements. They wait while `stack` is undefined and are omitted when it is
// null because there is no active stack. A card's `key` names it in
// the saved layout and never changes; `columns` (1 or 2) is its default width.
export function DashboardCards(props: {
  stack?: StackItem | null;
  cards?: { key: string; title: string; columns?: 1 | 2; children: ReactNode }[];
}): ReactNode;

// Draws the placements of a plugin-defined slot, <owner>.<name>, for the
// owner's UI: every plugin's, or only plugin's when it is given.
export function PluginSlot(props: { name: string; plugin?: string; props: object }): ReactNode;

// Parts that several plugins' UIs draw the same way, so a bundle needs no copy
// of its own.
// A line of status text, with a spinner while busy.
export function InlineStatus(props: { text: string; busy?: boolean }): ReactNode;
// A button that opens a confirmation dialog, and runs onConfirm if it is accepted.
export function ConfirmButton(props: {
  label: string;
  title: string;
  description?: string;
  confirmLabel: string;
  confirmVariant?: "default" | "destructive"; // default "default"
  disabled?: boolean;
  onConfirm: () => void;
}): ReactNode;
// A native select; its options are its children.
export function Select(props: { value: string; onChange: (value: string) => void; children: ReactNode }): ReactNode;

// Opens a dialog through the app's portal. render receives close, which ends
// the dialog with an optional result; dismissing it gives undefined.
export function openDialog<R>(
  render: (close: (result?: R) => void) => ReactNode,
  options: { title: string; description?: string },
): Promise<R | undefined>;

export function toast(message: string, options?: { tone?: "info" | "success" | "error" }): void;

// Opens a page placement, "<plugin id>.<placement id>", or one of the app's own
// screens: "stack", "checks", "overlays", "repos" or "jobs" (which opens the job
// in params.job, if given). It does nothing where the page has no screens around
// it, such as the web plugin's dashboard-only mode.
export function navigate(to: { page: string; params?: Record<string, string> }): void;

// Whether navigate goes anywhere here: false in dashboard-only mode, where a
// card should leave out a link to a screen.
export function useCanNavigate(): boolean;

export type HostCapabilities = {
  editor: boolean;
  terminal: boolean;
  keychain: boolean;
  transports: boolean;
  nativeMenus: boolean;
};

// Whether the signed-in user's role allows a method, a plugin's
// "<id>.<Method>". Hide the actions it does not.
export function can(method: string): boolean;

// Whether one of the calling plugin's own features is available: every plugin
// it needs runs (manifest.md, "Features"). Redraws as it turns on or off.
export function useFeature(id: string): boolean;

// Whether a plugin the calling plugin lists in its dependencies is enabled and
// running on the server. Redraws as it starts and stops.
export function usePluginAvailable(id: string): boolean;

export const host: {
  kind: "desktop" | "web";
  capabilities: HostCapabilities;
  openURL(url: string): Promise<void>;
  copyText(text: string): Promise<void>;
  openTerminal(command: string): Promise<void>;
};
```

- `call` reaches plugin methods only. The app's services are not part of the
  SDK; core data a plugin's UI needs comes through slot props. A method the
  manifest lists under `desktop.methods` goes to the plugin's desktop part on
  this computer, when the plugin is installed here; any other goes through the
  server, like the app's own calls. So a desktop plugin's UI, such as a
  transport's form, reaches its desktop part with no server connected.
- `onEvent` receives plugin events only. Jobs are followed with `useJob`.
- `host.openTerminal` opens a terminal window on this computer that runs a
  shell command line on the server the app is connected to, over SSH when the
  server is remote. Check `host.capabilities.terminal` first: a browser has no
  terminal to open.
- `useFeature` and `usePluginAvailable` follow the server's plugins, read
  again each time one changes state. Use `useFeature` for parts of a
  component that belong to a feature, such as a field that only applies with
  another plugin running; a whole placement that belongs to one names it in
  its own `feature` instead. A version range is checked by features only:
  `usePluginAvailable` is true for any running version.
- On the desktop every host capability is `true`, and `can` is always `true`.
  In a browser the server's roles decide (viewer, operator, admin; see
  [Forward](core-api.md#forward)), and the server refuses a call the role does not
  allow whether or not the UI hid it.
