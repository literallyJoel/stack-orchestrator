// version 0.1.0
export { openDialog } from "@/plugins/dialogs";
export { navigate } from "@/plugins/navigation";
export { DashboardCards } from "@/plugins/DashboardCards";
export { PluginSlot } from "@/plugins/Slot";
export { ConfirmButton, InlineStatus, Select } from "@/plugins/parts";
export declare const version = "0.1.0";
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
    "overlay.badges": {
        overlay: OverlayItem;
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
export declare const host: {
    kind: "desktop" | "web";
    capabilities: HostCapabilities;
    openURL(url: string): Promise<void>;
    copyText(text: string): Promise<void>;
    openTerminal(command: string): Promise<void>;
};
