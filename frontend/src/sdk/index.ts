// The UI SDK, which plugins import as @stack-orchestrator/ui-sdk from
// /sdk/ui-sdk.js. docs/plugins/ui-sdk.md is its contract: keep the two the same.
import { useContext, useEffect, useState } from "react";
import { toast as showToast } from "sonner";
import { api, pluginApi, statsApi } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import * as appHost from "@/lib/host";
import { useActions } from "@/lib/actions";
import { JobsContext, useJobOutput } from "@/lib/inlineJob";

export { openDialog } from "@/plugins/dialogs";
export { navigate } from "@/plugins/navigation";
export { DashboardCards } from "@/plugins/DashboardCards";
export { PluginSlot } from "@/plugins/Slot";
export { ConfirmButton, InlineStatus, Select } from "@/plugins/parts";

export const version = "0.1.0";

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
  "repo.actions": { repo: RepoItem };
  "worktree.actions": { worktree: WorktreeItem };
  "overlay.actions": { overlay: OverlayItem };
  "service.actions": { service: ServiceItem };
  "stack.actions": { stack: StackItem };
  "overlay.badges": { overlay: OverlayItem };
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
    const cause = (error as { cause?: { code?: number; message?: string; data?: unknown } }).cause;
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

/** The active stack's latest stats, or undefined until the first arrives. Samples stream in while the component is mounted. */
export function useStats(): StatsSnapshot | undefined {
  const [snapshot, setSnapshot] = useState<StatsSnapshot>();
  useEffect(() => {
    const stop = appHost.onEvent("stats.sample", (event) => setSnapshot(event.data as StatsSnapshot));
    statsApi.watch(true).catch(() => {});
    // A failure is not shown: the first sample arrives within seconds.
    statsApi.snapshot().then((first) => setSnapshot((current) => current ?? (first as StatsSnapshot)), () => {});
    return () => {
      stop();
      statsApi.watch(false).catch(() => {});
    };
  }, []);
  return snapshot;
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
