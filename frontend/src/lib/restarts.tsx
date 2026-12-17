import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import type { PluginTarget } from "./pluginTargets";
import { readJSONPreference, writePreference } from "./preferences";
import { useServerKey } from "@/lib/serverConnection";

/**
 * A change that applies only after a restart: of a plugin, on the server or
 * this computer, or of the app, which loads plugins' UI as it connects.
 */
export type PendingRestart =
  | { kind: "plugin"; group: PluginTarget; plugin: string; name: string }
  | { kind: "app"; plugin: string; name: string };

type Restarts = {
  pending: PendingRestart[];
  add: (restart: PendingRestart) => void;
  forget: (restart: PendingRestart) => void;
  clear: () => void;
};

const RestartsContext = createContext<Restarts>({ pending: [], add: () => {}, forget: () => {}, clear: () => {} });

const same = (a: PendingRestart, b: PendingRestart) =>
  a.kind === b.kind && a.plugin === b.plugin && (a.kind !== "plugin" || b.kind !== "plugin" || a.group === b.group);

// Plugin restarts outlive a reload of the app, so a reminder is not lost while
// the user waits for a job to finish; reloading is itself the app restart.
function read(key: string): PendingRestart[] {
  const stored = readJSONPreference(key);
  if (!Array.isArray(stored)) return [];
  return stored.filter((r): r is PendingRestart =>
    r?.kind === "plugin" && (r.group === "server" || r.group === "client")
      && typeof r.plugin === "string" && typeof r.name === "string");
}

export function RestartsProvider({ children }: { children: ReactNode }) {
  const key = useServerKey("pending-restarts");
  return <RestartQueue key={key} storageKey={key}>{children}</RestartQueue>;
}

function RestartQueue({ storageKey, children }: { storageKey: string; children: ReactNode }) {
  const [pending, setPending] = useState(() => read(storageKey));
  // A save can enqueue several changes before React renders, and a successful
  // restart can immediately reload the page. Persist each action synchronously.
  const current = useRef(pending);
  const update = useCallback((next: (before: PendingRestart[]) => PendingRestart[]) => {
    const after = next(current.current);
    if (after === current.current) return;
    current.current = after;
    setPending(after);
    const plugins = after.filter((r) => r.kind === "plugin");
    writePreference(storageKey, plugins.length ? JSON.stringify(plugins) : null);
  }, [storageKey]);
  const add = useCallback((restart: PendingRestart) =>
    update((before) => before.some((r) => same(r, restart)) ? before : [...before, restart]), [update]);
  const forget = useCallback((restart: PendingRestart) =>
    update((before) => before.filter((r) => !same(r, restart))), [update]);
  const clear = useCallback(() => update(() => []), [update]);

  const value = useMemo(() => ({ pending, add, forget, clear }), [pending, add, forget, clear]);
  return <RestartsContext.Provider value={value}>{children}</RestartsContext.Provider>;
}

export const useRestarts = () => useContext(RestartsContext);
