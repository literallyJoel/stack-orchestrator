import { createContext, useContext, useEffect, useMemo, useState } from "react";
import { pluginApi, type PluginInfo, type PluginPlacement } from "@/lib/api";
import { capabilities, kind, onEvent } from "@/lib/host";
import { useAsync } from "@/lib/useAsync";

/** A placement with the plugin version it comes from. */
export type Placed = PluginPlacement & { plugin: string; version: string };

/** The placements the app draws: read when it connects to a server, less those whose feature is off now. */
export const PlacementsContext = createContext<Placed[]>([]);

/** The plugins as last read, server's first, for the features and states the UI SDK's hooks report. */
export const PluginsContext = createContext<PluginInfo[]>([]);

/** The ID of the plugin whose UI is drawn here, for the UI SDK's hooks. */
export const PluginIdContext = createContext("");

/**
 * The placements of enabled, compatible plugins that this host can draw, by
 * order and then plugin ID: the server's plugins, and those installed on this
 * computer. A plugin enabled in both draws the server's, which match the
 * server's version of it.
 */
export function placementsOf(plugins: PluginInfo[], onThisComputer: PluginInfo[] = []): Placed[] {
  const drawn = (plugin: PluginInfo) => plugin.enabled && plugin.incompatible.length === 0;
  const fromServer = plugins.filter(drawn);
  return [...fromServer, ...onThisComputer.filter((p) => drawn(p) && !fromServer.some((s) => s.id === p.id))]
    .flatMap(({ id, version, placements }) => placements.map((p) => ({ ...p, plugin: id, version })))
    .filter((p) => (!p.hosts?.length || p.hosts.includes(kind)) &&
      (p.requires ?? []).every((name) => capabilities[name as keyof typeof capabilities]))
    .sort((a, b) => (a.order ?? 100) - (b.order ?? 100) || a.plugin.localeCompare(b.plugin));
}

/** Whether a plugin's feature is available, in plugins as last read. */
export function featureOn(plugins: PluginInfo[], plugin: string, feature: string): boolean {
  return plugins.find((p) => p.id === plugin)?.features.find((f) => f.id === feature)?.available ?? false;
}

type PluginSnapshots = { data?: PluginInfo[]; atConnect?: PluginInfo[] };

export type UIChange = { plugin: string; name: string; version?: string };

// Compare bundles before filtering live features. A service starting or stopping
// can change the available features without replacing any code in the app.
function changedBundles(loaded: Placed[], installed: Placed[], plugins: PluginInfo[]): UIChange[] {
  // The server picker loads current connection forms each time it opens.
  const versions = (items: Placed[]) => new Map(items
    .filter((p) => p.slot !== "connection.targetForm")
    .map((p) => [p.plugin, p.version]));
  const before = versions(loaded);
  const after = versions(installed);
  const changes: UIChange[] = [];
  for (const plugin of new Set([...before.keys(), ...after.keys()])) {
    const version = after.get(plugin);
    if (before.get(plugin) === version) continue;
    const name = plugins.find((p) => p.id === plugin)?.name ?? plugin;
    changes.push({ plugin, name, version });
  }
  return changes;
}

// Only feature gates update live. Replacing a placement's bundle requires
// reconnecting, even when the server already reports a new version.
export function usePluginPlacements(server: PluginSnapshots, desktop?: PluginSnapshots) {
  const known = useMemo(() => [...(server.data ?? []), ...(desktop?.data ?? [])], [server.data, desktop?.data]);
  const loaded = useMemo(() => placementsOf(server.atConnect ?? [], desktop?.atConnect), [server.atConnect, desktop?.atConnect]);
  const placements = useMemo(
    () => loaded.filter((p) => !p.feature || featureOn(known, p.plugin, p.feature)),
    [loaded, known],
  );
  const installedServer = server.data ?? server.atConnect;
  const installedDesktop = desktop?.data ?? desktop?.atConnect;
  const uiChanges = useMemo(
    () => changedBundles(loaded, placementsOf(installedServer ?? [], installedDesktop), known),
    [loaded, known, installedServer, installedDesktop],
  );
  return { known, placements, uiChanges };
}

/**
 * Installed plugins, read as the app connects and again each time one
 * changes state, which is when a feature may turn on or off. atConnect is the
 * first read, which placements come from: plugins with UI take effect when the
 * app next connects.
 */
export function useLivePlugins(list = pluginApi.list) {
  const [changes, setChanges] = useState(0);
  useEffect(() => onEvent("plugin.state", () => setChanges((c) => c + 1)), []);
  const plugins = useAsync(list, changes);
  const [atConnect, setAtConnect] = useState<PluginInfo[]>();
  if (!atConnect && plugins.data) setAtConnect(plugins.data);
  return { ...plugins, atConnect };
}

export function usePlacements(slot: string): Placed[] {
  return useContext(PlacementsContext).filter((p) => p.slot === slot);
}

/** A placement's key among every plugin's: "<plugin id>.<placement id>". */
export const placementKey = (p: Placed) => `${p.plugin}.${p.id}`;
