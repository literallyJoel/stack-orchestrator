import { useEffect, useState } from "react";
import { statsApi } from "@/lib/api";
import { kind, onEvent } from "@/lib/host";

/** What the dashboard does to the page itself; tests replace `reload`. */
export const page = { reload: () => window.location.reload() };

// The server samples stats every few seconds, so this long without one means
// the connection is gone, or the server is.
const staleAfter = 20_000;
const probeEvery = 5_000;
// A page that reloads and still gets no samples is not stuck in a loop.
const reloadedKey = "orchestrator:display-reloaded";
const reloadGap = 30_000;

// How long the read that tells a lost connection from a server that cannot
// measure may take.
const answerWithin = 5_000;

/**
 * Whether the connection to the server is gone, which means the dashboard is
 * showing old data. It follows the stats.sample events the dashboard's cards
 * read, and starts counting when the dashboard opens. A server that is there
 * but sends no samples, because Docker is down or the stack's compose files
 * cannot be read, is not stale: once samples stop, a read over the same
 * connection tells the two apart, and only a read that fails counts.
 */
export function useStale(): boolean {
  const [stale, setStale] = useState(false);
  useEffect(() => {
    let last = Date.now();
    let checkedAt = 0;
    let checking = false;
    let stopped = false;
    const off = onEvent("stats.sample", () => {
      last = Date.now();
      setStale(false);
    });
    const check = async () => {
      if (Date.now() - last <= staleAfter) {
        setStale(false);
        return;
      }
      if (checking || Date.now() - checkedAt < probeEvery) return;
      checking = true;
      checkedAt = Date.now();
      const alive = await answers();
      checking = false;
      if (!stopped) setStale(!alive);
    };
    const timer = setInterval(() => void check(), 2_000);
    return () => {
      stopped = true;
      off();
      clearInterval(timer);
    };
  }, []);
  return stale;
}

/** Whether the server answers a cheap read, which it serves from memory, over the app's connection. */
async function answers(): Promise<boolean> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    await Promise.race([
      statsApi.diskUsage(),
      new Promise((_, reject) => { timer = setTimeout(() => reject(new Error("no answer")), answerWithin); }),
    ]);
    return true;
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Brings a stale display back without anyone touching it. The browser's
 * connection does not reopen once it has closed, so it asks the server whether
 * it is back and then loads the page again, at most every half minute.
 */
export function useRecover(stale: boolean, enabled: boolean) {
  useEffect(() => {
    if (!stale || !enabled || kind !== "web") return;
    let stopped = false;
    const probe = async () => {
      try {
        const response = await fetch(new URL("/access.json", window.location.href), { cache: "no-store" });
        if (stopped || response.status >= 500) return;
        if (recentlyReloaded()) return;
        remember();
        page.reload();
      } catch {
        // Still unreachable: ask again.
      }
    };
    const timer = setInterval(probe, probeEvery);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [stale, enabled]);
}

function recentlyReloaded() {
  try {
    return Date.now() - Number(window.sessionStorage.getItem(reloadedKey)) < reloadGap;
  } catch {
    return false;
  }
}

function remember() {
  try {
    window.sessionStorage.setItem(reloadedKey, String(Date.now()));
  } catch {
    // Without storage the gap is not kept; the probe's own interval still spaces reloads.
  }
}

/** Keeps the screen on while `active`, where the browser can. A refusal is fine: the display just may sleep. */
export function useWakeLock(active: boolean) {
  useEffect(() => {
    if (!active || !("wakeLock" in navigator)) return;
    let stopped = false;
    let lock: WakeLockSentinel | undefined;
    const acquire = async () => {
      try {
        const next = await navigator.wakeLock.request("screen");
        if (stopped) await next.release();
        else lock = next;
      } catch {
        // Refused, such as on battery saver: nothing to do.
      }
    };
    // A browser releases the lock when the page is hidden.
    const visible = () => document.visibilityState === "visible" && void acquire();
    void acquire();
    document.addEventListener("visibilitychange", visible);
    return () => {
      stopped = true;
      document.removeEventListener("visibilitychange", visible);
      lock?.release().catch(() => undefined);
    };
  }, [active]);
}
