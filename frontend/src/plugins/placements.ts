import { createContext, useContext } from "react";
import type { PluginInfo, PluginPlacement } from "@/lib/api";
import { capabilities, kind } from "@/lib/host";

/** A placement with the plugin version it comes from. */
export type Placed = PluginPlacement & { plugin: string; version: string };

/** The placements the app draws, read once when it connects to a server. */
export const PlacementsContext = createContext<Placed[]>([]);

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

export function usePlacements(slot: string): Placed[] {
  return useContext(PlacementsContext).filter((p) => p.slot === slot);
}

/** A placement's key among every plugin's: "<plugin id>.<placement id>". */
export const placementKey = (p: Placed) => `${p.plugin}.${p.id}`;
