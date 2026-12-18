// version 0.1.1
export { openDialog } from "@/plugins/dialogs";
export { navigate, useCanNavigate } from "@/plugins/navigation";
export { DashboardCards } from "@/plugins/DashboardCards";
export { PluginSlot } from "@/plugins/Slot";
export { ConfirmButton, InlineStatus, Select } from "@/plugins/parts";
export declare const version = "0.1.1";
export type Annotations = Record<string, unknown>;
export type RepoItem = {
    name: string;
    path: string;
    branch: string;
    ahead: number;
    behind: number;
    changed: number;
    conflicted: number;
};
export type WorktreeItem = {
    repo: string;
    branch: string;
    path: string;
};
export type OverlayItem = {
    id: string;
    active: boolean;
    repos: {
        repo: string;
        branch: string;
    }[];
    annotations: Annotations;
};
/** What an overlay.source placement hands the New overlay dialogs to fill in. */
export type OverlaySource = {
    name?: string;
    repos: {
        repo: string;
        branch: string;
    }[];
};
export type ServiceItem = {
    stackId: string;
    name: string;
};
export type StackItem = {
    id: string;
    name: string;
    active: boolean;
};
export type SavedServer = {
    id: string;
    transport: string;
    label?: string;
    settings?: unknown;
};
/** The props each slot passes to its placements' components. */
export type SlotProps = {
    "repos.actions": {};
    "repo.actions": {
        repo: RepoItem;
    };
    "worktree.actions": {
        worktree: WorktreeItem;
    };
    "overlay.actions": {
        overlay: OverlayItem;
    };
    "service.actions": {
        service: ServiceItem;
    };
    "stack.actions": {
        stack: StackItem;
    };
    "repo.badges": {
        repo: RepoItem;
    };
    "overlay.badges": {
        overlay: OverlayItem;
    };
    "overlay.source": {
        onPick: (source: OverlaySource) => void;
    };
    "dashboard.card": {
        stack: StackItem;
    };
    "settings.section": {};
    "setup.step": {};
    "nav.header": {
        server: {
            label: string;
        };
    };
    page: {
        params: Record<string, string>;
    };
    background: {};
    "connection.targetForm": {
        server: SavedServer;
        onChange: (server: SavedServer) => void;
        error?: string;
    };
};
/** The error call rejects with; code and data as in protocol.md "Errors". */
export declare class CallError extends Error {
    code: number;
    data?: unknown;
    constructor(message: string, code: number, data?: unknown);
}
/**
 * Calls a plugin method, <id>.<Method>, with positional arguments: on this
 * computer when it is one of the desktop part's methods, on the server otherwise.
 */
export declare function call<T = unknown>(method: string, ...args: unknown[]): Promise<T>;
/** Listens for a plugin event, <id>.<name>. Returns a function that stops listening. */
export declare function onEvent<T = unknown>(name: string, fn: (data: T) => void): () => void;
export type Job = {
    id: string;
    title: string;
    status: "running" | "succeeded" | "failed" | "cancelled";
    startedAt: string;
    endedAt: string;
    error?: string;
};
/** Follows a job, such as one a plugin method returned: its latest state and output lines. */
export declare function useJob(id: string | null): {
    job?: Job;
    lines: string[];
};
/** Every job the app knows of. */
export declare function useJobs(): Job[];
/** Returns watchJob, which shows a toast when the job ends, as the app does for its own jobs. */
export declare function useWatchJob(): (id: string, notice: {
    title: string;
    description: string;
}) => void;
export declare function cancelJob(id: string): Promise<void>;
export type ContainerStats = {
    service: string;
    container: string;
    cpuPercent: number;
    memoryBytes: number;
    memoryLimitBytes: number;
    networkInBytes: number;
    networkOutBytes: number;
    restarts: number;
};
export type HostStats = {
    cpuPercent: number;
    memoryUsedBytes: number;
    memoryTotalBytes: number;
    diskUsedBytes: number;
    diskTotalBytes: number;
};
export type StatsSnapshot = {
    time: string;
    stackId: string;
    containers: ContainerStats[];
    host: HostStats;
};
/** The active stack's latest stats, or undefined until the first arrives. Samples stream in while the component is mounted. */
export declare function useStats(): StatsSnapshot | undefined;
/** The host's and a stack's samples over a window, as columns: `times[i]` goes with the i-th value of every list. */
export type StatsHistory = {
    stackId: string;
    intervalSeconds: number;
    times: number[];
    host: {
        cpuPercent: (number | null)[];
        memoryUsedBytes: (number | null)[];
        diskUsedBytes: (number | null)[];
    };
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
/**
 * The server's own history of the host and the stack's containers over the last
 * windowSeconds (up to a day), which it samples every 10 seconds whether or not
 * anything watches, so a graph has data when it opens. Refreshed every 15
 * seconds. stackId defaults to the active stack.
 */
export declare function useStatsHistory(windowSeconds?: number, stackId?: string): StatsHistory | undefined;
/** How a container is doing: its state, health check, uptime, last exit and restarts. */
export type ContainerHealth = {
    service: string;
    container: string;
    state: "running" | "exited" | "restarting" | "paused" | "created" | "dead" | "removing" | string;
    health: "healthy" | "unhealthy" | "starting" | "none";
    startedAt?: string;
    finishedAt?: string;
    exitCode: number;
    oomKilled: boolean;
    restarts: number;
    lastRestartAt?: string;
};
/** Each container of a stack, as of the server's last sample (at most 10 seconds old). Refreshed every 10 seconds. */
export declare function useHealth(stackId?: string): ContainerHealth[] | undefined;
/** Something that needs a person's attention. */
export type AttentionItem = {
    id: string;
    severity: "critical" | "warning" | "info";
    kind: string;
    message: string;
    target: {
        kind: "service" | "stack" | "job" | "endpoint" | "host" | "docker";
        id?: string;
    };
};
/** What needs attention now, most severe first; [] when all is well. Refreshed every 10 seconds. */
export declare function useAttention(): AttentionItem[] | undefined;
/** One thing that happened, for the timeline. */
export type ActivityItem = {
    id: number;
    time: string;
    kind: string;
    severity: "info" | "success" | "warning" | "error";
    message: string;
    stack?: string;
    service?: string;
    overlay?: string;
    branches?: Record<string, string>;
    job?: string;
    status?: "succeeded" | "failed" | "cancelled";
    count?: number;
    since?: string;
};
/**
 * The newest `limit` items of the server's activity log, newest first, kept up to date by the `activity.item`
 * event. An item the server changes (a container's restart count) is sent again with its ID: it replaces the old one.
 */
export declare function useActivity(limit?: number): ActivityItem[] | undefined;
/** A stack of the workspace and how it is running. */
export type StackOverview = {
    id: string;
    name: string;
    active: boolean;
    containers: number;
    running: number;
    total: number;
    unhealthy: number;
};
/** Every stack of the workspace. Refreshed every 10 seconds. */
export declare function useStacksOverview(): StackOverview[] | undefined;
/** An HTTP endpoint of the active stack and how it has been doing. */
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
    recent: {
        time: number;
        up: boolean;
        latencyMs: number;
    }[];
};
export type EndpointsReport = {
    stackId: string;
    probing: boolean;
    endpoints: EndpointStatus[];
};
/** The active stack's endpoints, probed from the server every 30 seconds while it runs. Refreshed every 15 seconds. */
export declare function useEndpoints(stackId?: string): EndpointsReport | undefined;
export type DiskKind = {
    count: number;
    active: number;
    sizeBytes: number;
    reclaimableBytes: number;
};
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
/** Docker's disk use, measured every 10 minutes: undefined while loading, null until the server has measured it. */
export declare function useDiskUsage(): DiskUsage | null | undefined;
/**
 * Removes what Docker keeps that nothing uses, as a job: stopped containers,
 * unused networks, images no container uses and unused build cache, and with
 * volumes, anonymous volumes no container uses. Named volumes are kept. The
 * job measures Docker's disk use again before it ends. Only admins may.
 */
export declare function pruneDocker(volumes: boolean): Promise<Job>;
/** What a service's code is running from. */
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
    run: {
        kind: "main" | "overlay" | "temporary";
        overlay: string;
        returnTo: string;
    };
    services: {
        service: string;
        image: string;
        repos: RunningRepo[];
    }[];
};
/**
 * What the stack runs from: the run, and each service's repos with branch and
 * commit. The deployed revision is the deploy plugin's: read it with
 * call("deploy.Status", stackId) and compare its current.commits with `commit`.
 * Refreshed every 30 seconds.
 */
export declare function useRunning(stackId?: string): RunningInfo | undefined;
export declare function toast(message: string, options?: {
    tone?: "info" | "success" | "error";
}): void;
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
export declare function can(method: string): boolean;
/**
 * Whether one of the calling plugin's own features is available: every plugin
 * it needs runs (manifest.md, "Features"). Redraws as it turns on or off.
 */
export declare function useFeature(id: string): boolean;
/**
 * Whether a plugin the calling plugin lists in its dependencies is enabled and
 * running on the server. Redraws as it starts and stops.
 */
export declare function usePluginAvailable(id: string): boolean;
export declare const host: {
    kind: "desktop" | "web";
    capabilities: HostCapabilities;
    openURL(url: string): Promise<void>;
    copyText(text: string): Promise<void>;
    openTerminal(command: string): Promise<void>;
};
