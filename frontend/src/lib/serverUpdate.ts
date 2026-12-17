import { useSyncExternalStore } from "react";
import { connectionApi, serverApi, type ServerUpdateProgress } from "@/lib/api";
import type { UpdateRange } from "@/lib/releaseNotes";
import { errorMessage } from "@/lib/format";
import { callAfresh, kind, onEvent } from "@/lib/host";

/**
 * An update of the connected server. It lives outside React, as reconnecting
 * replaces the workspace that started it, and its progress has to stay shown.
 */
export type ServerUpdateRun = {
  /** Whether its progress is shown. */
  open: boolean;
  running: boolean;
  progress?: ServerUpdateProgress;
  range?: UpdateRange;
  /** Why it failed, when it did. */
  error?: string;
  /** Set once a browser's server has restarted, which loses the page's connection: closing loads the page again. */
  reload?: boolean;
};

let run: ServerUpdateRun = { open: false, running: false };
const listeners = new Set<() => void>();

function set(next: Partial<ServerUpdateRun>) {
  run = { ...run, ...next };
  listeners.forEach((listener) => listener());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useServerUpdate() {
  return useSyncExternalStore(subscribe, () => run);
}

/**
 * Updates the connected server and shows each step; while one runs, shows it
 * again. The app updates it to the app's version, a browser to the latest
 * release.
 */
export async function updateServer(range?: UpdateRange) {
  if (run.running) {
    set({ open: true });
    return;
  }
  set({ open: true, running: true, range, progress: undefined, error: undefined, reload: false });
  try {
    await (kind === "web" ? updateFromBrowser() : updateFromApp());
  } catch (e) {
    set({ error: errorMessage(e) });
  } finally {
    set({ running: false });
  }
}

/** The app runs the steps itself and reports each as an event. */
async function updateFromApp() {
  const stop = onEvent("server-update:progress", (event) => set({ progress: event.data as ServerUpdateProgress }));
  try {
    const progress = await connectionApi.updateServer();
    const failure = progress.steps.find((step) => step.state === "failed");
    set({ progress, error: failure && (failure.detail || failure.label) });
  } finally {
    stop();
  }
}

/** How often, and for how long, a browser asks whether the server is back on the new version. */
const reconnectEvery = 1000;
const reconnectFor = 2 * 60_000;

/**
 * A browser can't reach the server's command line, so the server installs
 * the release and restarts itself, and the browser then asks it again on a
 * new connection until it answers with the new version.
 */
async function updateFromBrowser() {
  const [info, updates] = await Promise.all([serverApi.info(), serverApi.updates()]);
  let installed = updates.latest;
  const steps: [string, () => Promise<string>][] = [
    ["Check the server and its jobs", async () => {
      if (info.runningJobs > 0) {
        set({ progress: { ...run.progress!, jobsRunning: true } });
        throw new Error(`${info.runningJobs} running`);
      }
      return `It runs ${info.version}, with no jobs running.`;
    }],
    [`Download and verify ${updates.latest}, then install it`, async () => {
      const updated = await serverApi.update();
      installed = updated.version;
      set({ reload: true });
      return `Installed ${updated.version}. Restarting: ${updated.restart}.`;
    }],
    ["Reconnect and confirm the version", async () => {
      let running = "";
      for (const deadline = Date.now() + reconnectFor; Date.now() < deadline;) {
        await new Promise((resolve) => setTimeout(resolve, reconnectEvery));
        running = await callAfresh("ServerService.Info").then((now) => (now as typeof info).version, () => running);
        if (running === installed) return `It runs ${running}.`;
      }
      throw new Error(running ? `The server still runs ${running}` : "The server did not come back");
    }],
  ];

  set({ progress: { server: info.host, version: updates.latest, steps: steps.map(([label]) => ({ label, state: "pending" })) } });
  const mark = (i: number, state: string, detail?: string) =>
    set({ progress: { ...run.progress!, steps: run.progress!.steps.map((s, j) => (j === i ? { ...s, state, detail } : s)) } });
  for (const [i, [, step]] of steps.entries()) {
    mark(i, "running");
    try {
      mark(i, "done", await step());
    } catch (e) {
      mark(i, "failed", errorMessage(e));
      throw e;
    }
  }
}

/** Hides the progress; an update still running carries on. A browser whose server restarted loads the page again. */
export function closeServerUpdate() {
  if (run.reload && !run.running) location.reload();
  set({ open: false });
}
