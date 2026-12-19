// The UI SDK, which plugins import as @stack-orchestrator/ui-sdk from
// /sdk/ui-sdk.js. docs/plugins/ui-sdk.md is its contract: keep the two the same.
import { useCallback, useContext, useEffect, useState, useSyncExternalStore } from "react";
import { liveSnapshot } from "@/lib/liveSnapshot";
import { toast as showToast } from "sonner";
import { activityApi, api, pluginApi, statsApi } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import * as appHost from "@/lib/host";
import { useActions } from "@/lib/actions";
import { JobsContext, useJobOutput } from "@/lib/inlineJob";
import { featureOn, PluginIdContext, PluginsContext } from "@/plugins/placements";

export { openDialog } from "@/plugins/dialogs";
export { navigate, useCanNavigate } from "@/plugins/navigation";
export { DashboardCards } from "@/plugins/DashboardCards";
export { PluginSlot } from "@/plugins/Slot";
export { ConfirmButton, InlineStatus, Select } from "@/plugins/parts";

export const version = "0.1.1";

export type Annotations = Record<string, unknown>; // keyed "<plugin id>.<name>"

export type RepoItem = {
  name: string;
  path: string;
  branch: string; // "" when detached
  ahead: number;
  behind: number;
  changed: number; // files with local changes
  conflicted: number;
};
export type WorktreeItem = { repo: string; branch: string; path: string };
export type OverlayItem = {
  id: string;
  active: boolean;
  repos: { repo: string; branch: string }[];
  annotations: Annotations;
};
/** What an overlay.source placement hands the New overlay dialogs to fill in. */
export type OverlaySource = { name?: string; repos: { repo: string; branch: string }[] };
export type ServiceItem = { stackId: string; name: string };
export type StackItem = { id: string; name: string; active: boolean };
export type SavedServer = {
  id: string; // "" for a server not yet saved
  transport: string; // the plugin ID of the transport that reaches it
  label?: string; // shown in the server picker
  settings?: unknown; // the transport's own
};

/** The props each slot passes to its placements' components. */
export type SlotProps = {
  "repos.actions": {};
  "repo.actions": { repo: RepoItem };
  "worktree.actions": { worktree: WorktreeItem };
  "overlay.actions": { overlay: OverlayItem };
  "service.actions": { service: ServiceItem };
  "stack.actions": { stack: StackItem };
  "repo.badges": { repo: RepoItem };
  "overlay.badges": { overlay: OverlayItem };
  "overlay.source": { onPick: (source: OverlaySource) => void };
  "dashboard.card": { stack: StackItem };
  "settings.section": {};
  "setup.step": {};
  "nav.header": { server: { label: string } };
  page: { params: Record<string, string> };
  background: {};
  "connection.targetForm": { server: SavedServer; onChange: (server: SavedServer) => void; error?: string };
};

/** The error call rejects with; code and data as in protocol.md "Errors". */
export class CallError extends Error {
  code: number;
  data?: unknown;

  constructor(message: string, code: number, data?: unknown) {
    super(message);
    this.name = "CallError";
    this.code = code;
    this.data = data;
  }
}

/**
 * Calls a plugin method, <id>.<Method>, with positional arguments: on this
 * computer when it is one of the desktop part's methods, on the server otherwise.
 */
export async function call<T = unknown>(method: string, ...args: unknown[]): Promise<T> {
  try {
    return await pluginApi.call(method, args);
  } catch (error) {
    // The app passes the server's error object on as the cause.
    const cause = (error as { cause?: { code?: number; message?: string; data?: unknown } } | null)?.cause;
    throw new CallError(cause?.message ?? errorMessage(error), cause?.code ?? 1, cause?.data);
  }
}

/** Listens for a plugin event, <id>.<name>. Returns a function that stops listening. */
export function onEvent<T = unknown>(name: string, fn: (data: T) => void): () => void {
  return appHost.onEvent(name, (event) => fn(event.data));
}

export type Job = {
  id: string;
  title: string;
  status: "running" | "succeeded" | "failed" | "cancelled";
  startedAt: string;
  endedAt: string;
  error?: string;
};

/** Follows a job, such as one a plugin method returned: its latest state and output lines. */
export function useJob(id: string | null): { job?: Job; lines: string[] } {
  const job = useContext(JobsContext).find((entry) => entry.id === id);
  return { job, lines: useJobOutput(id, job?.status === "running") };
}

/** Every job the app knows of. */
export function useJobs(): Job[] {
  return useContext(JobsContext);
}

/** Returns watchJob, which shows a toast when the job ends, as the app does for its own jobs. */
export function useWatchJob(): (id: string, notice: { title: string; description: string }) => void {
  return useActions().watchJob;
}

export function cancelJob(id: string): Promise<void> {
  return api.cancelJob(id);
}

export type ContainerStats = {
  service: string;
  container: string;
  cpuPercent: number; // of one CPU
  memoryBytes: number;
  memoryLimitBytes: number;
  networkInBytes: number;
  networkOutBytes: number;
  restarts: number;
};

export type HostStats = {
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

// StatsService.Watch is a switch per connection. All mounted consumers
// share one subscription until the last one leaves.
const statsListeners = new Set<() => void>();
let latestStats: StatsSnapshot | undefined;
let stopStats: (() => void) | undefined;

function subscribeStats(notify: () => void) {
  statsListeners.add(notify);
  if (statsListeners.size === 1) {
    stopStats = liveSnapshot<StatsSnapshot>(
      (receive) => appHost.onEvent("stats.sample", (event) => receive(event.data as StatsSnapshot)),
      () => statsApi.snapshot() as Promise<StatsSnapshot>,
      (next) => {
        latestStats = next;
        statsListeners.forEach((listener) => listener());
      },
      () => {}, // A failed initial read can recover on the next sample.
    );
    statsApi.watch(true).catch(() => {});
  }
  return () => {
    statsListeners.delete(notify);
    if (statsListeners.size) return;
    stopStats?.();
    stopStats = undefined;
    latestStats = undefined;
    statsApi.watch(false).catch(() => {});
  };
}

/** The active stack's latest stats, or undefined until the first arrives. Samples stream in while the component is mounted. */
export function useStats(): StatsSnapshot | undefined {
  return useSyncExternalStore(subscribeStats, () => latestStats);
}

/**
 * Calls fetch now and every intervalMs while the component is mounted, skipping
 * the calls while the page is hidden. Keep the last reading only for the same stack.
 */
function usePolled<T>(fetch: (stackId: string) => Promise<T>, intervalMs: number, stackId = "", revision?: string | number): T | undefined {
  const [reading, setReading] = useState<{ stackId: string; value: T }>();
  useEffect(() => {
    let live = true;
    let inFlight = false;
    const load = async () => {
      if (inFlight || document.visibilityState === "hidden") return;
      inFlight = true;
      try {
        const value = await fetch(stackId);
        if (live) setReading({ stackId, value });
      } catch {
        // Keep the last reading through a transient failure.
      } finally {
        inFlight = false;
      }
    };
    load();
    const timer = setInterval(load, intervalMs);
    document.addEventListener?.("visibilitychange", load);
    return () => {
      live = false;
      clearInterval(timer);
      document.removeEventListener?.("visibilitychange", load);
    };
  }, [fetch, intervalMs, stackId, revision]);
  return reading?.stackId === stackId ? reading.value : undefined;
}

/** The host's and a stack's samples over a window, as columns: `times[i]` goes with the i-th value of every list. */
export type StatsHistory = {
  stackId: string;
  intervalSeconds: number; // the spacing of the points
  times: number[]; // Unix seconds, oldest first
  host: {
    cpuPercent: (number | null)[]; // of all CPUs
    memoryUsedBytes: (number | null)[];
    diskUsedBytes: (number | null)[];
  };
  hostMemoryTotalBytes: number;
  hostDiskTotalBytes: number;
  containers: {
    service: string;
    container: string;
    cpuPercent: (number | null)[]; // of one CPU
    memoryBytes: (number | null)[];
    networkInBytes: (number | null)[]; // cumulative
    networkOutBytes: (number | null)[]; // cumulative
    restarts: (number | null)[];
  }[]; // null where the container was not running
};

/**
 * The server's own history of the host and the stack's containers over the last
 * windowSeconds (up to a day), which it samples every 10 seconds whether or not
 * anything watches, so a graph has data when it opens. Refreshed every 15
 * seconds. stackId defaults to the active stack.
 */
export function useStatsHistory(windowSeconds = 3600, stackId = ""): StatsHistory | undefined {
  return usePolled(useCallback((id: string) => statsApi.history(id, windowSeconds) as Promise<StatsHistory>, [windowSeconds]), 15_000, stackId);
}

/** How a container is doing: its state, health check, uptime, last exit and restarts. */
export type ContainerHealth = {
  service: string;
  container: string;
  state: "running" | "exited" | "restarting" | "paused" | "created" | "dead" | "removing" | string;
  health: "healthy" | "unhealthy" | "starting" | "none";
  startedAt?: string; // uptime is the time since, while it runs
  finishedAt?: string; // left out while it runs
  exitCode: number; // of its last exit
  oomKilled: boolean;
  restarts: number;
  lastRestartAt?: string; // left out when it has not restarted
};

/** Each container of a stack, as of the server's last sample (at most 10 seconds old). Refreshed every 10 seconds. */
export function useHealth(stackId = ""): ContainerHealth[] | undefined {
  return usePolled(statsApi.health, 10_000, stackId) as ContainerHealth[] | undefined;
}

/** Something that needs a person's attention. */
export type AttentionItem = {
  id: string; // stable while the problem lasts
  severity: "critical" | "warning" | "info";
  kind: string;
  message: string; // one short sentence
  target: { kind: "service" | "stack" | "job" | "endpoint" | "host" | "docker"; id?: string };
};

/** What needs attention now, most severe first; [] when all is well. Refreshed every 10 seconds. */
export function useAttention(): AttentionItem[] | undefined {
  return usePolled(useCallback(() => statsApi.attention() as Promise<AttentionItem[]>, []), 10_000);
}

/** One thing that happened, for the timeline. */
export type ActivityItem = {
  id: number; // rises with each item
  time: string;
  kind: string; // such as "job.finished", "deploy.finished", "container.restarted", "overlay.switched"
  severity: "info" | "success" | "warning" | "error";
  message: string; // one line
  stack?: string;
  service?: string;
  overlay?: string;
  branches?: Record<string, string>; // repo to branch at activation
  job?: string; // the job's ID
  status?: "succeeded" | "failed" | "cancelled"; // of a finished job
  count?: number; // an item that stands for several (a container's restarts): how many
  since?: string; // and when the first was; `time` is then when the latest was
};

function mergeActivity(base: ActivityItem[], updates: ActivityItem[], limit: number) {
  const items = new Map(base.map((item) => [item.id, item]));
  for (const item of updates) items.set(item.id, item);
  return [...items.values()].sort((a, b) => b.id - a.id).slice(0, limit);
}

/**
 * The newest `limit` items of the server's activity log, newest first, kept up to date by the `activity.item`
 * event. An item the server changes (a container's restart count) is sent again with its ID: it replaces the old one.
 */
export function useActivity(limit = 50): ActivityItem[] | undefined {
  const [items, setItems] = useState<ActivityItem[]>();
  useEffect(() => {
    let live = true;
    const stop = appHost.onEvent("activity.item", (event) => {
      const item = event.data as ActivityItem;
      setItems((current) => mergeActivity(current ?? [], [item], limit));
    });
    activityApi.recent(limit).then(
      (first) => {
        // Events received while the snapshot was in flight are newer.
        if (live) setItems((current) => mergeActivity(first as ActivityItem[], current ?? [], limit));
      },
      () => {},
    );
    return () => {
      live = false;
      stop();
    };
  }, [limit]);
  return items;
}

/** A stack of the workspace and how it is running. */
export type StackOverview = {
  id: string;
  name: string;
  active: boolean;
  containers: number;
  running: number; // services with a container running
  total: number; // services it defines (the active stack) or that have a container (another)
  unhealthy: number; // containers unhealthy, restarting or dead
};

/** Every stack of the workspace. Refreshed every 10 seconds. */
export function useStacksOverview(): StackOverview[] | undefined {
  const [revision, setRevision] = useState(0);
  useEffect(() => appHost.onEvent("config:changed", () => setRevision((current) => current + 1)), []);
  return usePolled(useCallback(() => statsApi.stacksOverview() as Promise<StackOverview[]>, []), 10_000, "", revision);
}

/** An HTTP endpoint of the active stack and how it has been doing. */
export type EndpointStatus = {
  id: string;
  name: string;
  service: string; // "" when unknown
  source: "port" | "traefik" | "config";
  url: string;
  expectedStatus?: number; // else any status below 500 is up
  checked: boolean; // false until the first probe; the fields below are then zero
  up: boolean;
  statusCode: number; // 0 when there was no answer
  latencyMs: number;
  error?: string; // why there was no answer: "timed out", "connection refused"…
  checkedAt?: string;
  since?: string; // when it last went up or down
  consecutiveFailures: number;
  uptimePercent: number | null; // of the probes kept (a day); null before the first
  checks: number;
  certExpiresAt?: string; // https only
  recent: { time: number; up: boolean; latencyMs: number }[]; // the latest 30 probes, oldest first
};

export type EndpointsReport = {
  stackId: string;
  probing: boolean; // the stack has a container running, so the endpoints are being probed
  endpoints: EndpointStatus[];
};

/** The active stack's endpoints, probed from the server every 30 seconds while it runs. Refreshed every 15 seconds. */
export function useEndpoints(stackId = ""): EndpointsReport | undefined {
  return usePolled(statsApi.endpoints, 15_000, stackId) as EndpointsReport | undefined;
}

export type DiskKind = { count: number; active: number; sizeBytes: number; reclaimableBytes: number };

/** What Docker uses on disk, as docker system df reports it. */
export type DiskUsage = {
  time: string;
  images: DiskKind;
  containers: DiskKind;
  volumes: DiskKind;
  buildCache: DiskKind;
  totalBytes: number;
  reclaimableBytes: number;
};

function useFinishedJobsKey() {
  return JSON.stringify(useJobs().filter((job) => job.status !== "running").map((job) => job.id));
}

/** Docker's disk use, measured every 10 minutes: undefined while loading, null until the server has measured it. */
export function useDiskUsage(): DiskUsage | null | undefined {
  const fetch = useCallback(() => statsApi.diskUsage() as Promise<DiskUsage | null>, []);
  return usePolled(fetch, 60_000, "", useFinishedJobsKey());
}

/**
 * Removes what Docker keeps that nothing uses, as a job: stopped containers,
 * unused networks, images no container uses and unused build cache, and with
 * volumes, anonymous volumes no container uses. Named volumes are kept. The
 * job measures Docker's disk use again before it ends. Only admins may.
 */
export function pruneDocker(volumes: boolean): Promise<Job> {
  return statsApi.pruneDocker(volumes) as Promise<Job>;
}

/** What a service's code is running from. */
export type RunningRepo = {
  repo: string;
  overlay: string; // the overlay whose worktree runs, "" for the main checkout
  branch: string; // "" when detached
  commit: string; // short hash
  subject: string; // the commit's first line
  ahead: number; // of the branch's upstream, 0 when it has none
  behind: number;
  changed: number; // files with local changes
  error?: string;
};

export type RunningInfo = {
  stackId: string;
  time: string;
  run: { kind: "main" | "overlay" | "temporary"; overlay: string; returnTo: string };
  services: { service: string; image: string; repos: RunningRepo[] }[];
};

/**
 * What the stack runs from: the run, and each service's repos with branch and
 * commit. The deployed revision is the deploy plugin's: read it with
 * call("deploy.Status", stackId) and compare its current.commits with `commit`.
 * Refreshed every 30 seconds.
 */
export function useRunning(stackId = ""): RunningInfo | undefined {
  return usePolled(statsApi.running, 30_000, stackId, useFinishedJobsKey()) as RunningInfo | undefined;
}

export function toast(message: string, options?: { tone?: "info" | "success" | "error" }): void {
  ({ info: showToast.info, success: showToast.success, error: showToast.error })[options?.tone ?? "info"](message);
}

export type HostCapabilities = {
  editor: boolean;
  terminal: boolean;
  keychain: boolean;
  transports: boolean;
  nativeMenus: boolean;
};

/**
 * Whether the signed-in user's role allows a method, a plugin's `<id>.<Method>`.
 * Hide the actions it does not. On the desktop every method is allowed.
 */
export function can(method: string): boolean {
  return appHost.can(method);
}

/**
 * Whether one of the calling plugin's own features is available: every plugin
 * it needs runs (manifest.md, "Features"). Redraws as it turns on or off.
 */
export function useFeature(id: string): boolean {
  return featureOn(useContext(PluginsContext), useContext(PluginIdContext), id);
}

/**
 * Whether a plugin the calling plugin lists in its dependencies is enabled and
 * running on the server. Redraws as it starts and stops.
 */
export function usePluginAvailable(id: string): boolean {
  return useContext(PluginsContext).some((p) => p.id === id && p.enabled && p.state === "running");
}

export const host: {
  kind: "desktop" | "web";
  capabilities: HostCapabilities;
  openURL(url: string): Promise<void>;
  copyText(text: string): Promise<void>;
  openTerminal(command: string): Promise<void>;
} = {
  kind: appHost.kind,
  capabilities: appHost.capabilities,
  openURL: (url) => appHost.openURL(url),
  copyText: async (text) => {
    await appHost.copyText(text);
  },
  openTerminal: (command) => pluginApi.openTerminal(command),
};
