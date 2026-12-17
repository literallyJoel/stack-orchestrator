import { useCallback, useEffect } from "react";
import type { PluginOffer } from "@/lib/api";
import { pluginsFor, type PluginTarget } from "@/lib/pluginTargets";
import { can, capabilities } from "@/lib/host";
import { useAsync } from "@/lib/useAsync";
import { useLivePlugins } from "@/plugins/placements";

const catalogueIntervalMs = 6 * 60 * 60 * 1000;

/** One inventory and catalogue per installation, shared by the sidebar and both settings pages. */
export function usePluginGroup(target: PluginTarget) {
  const api = pluginsFor(target);
  const desktop = target === "client";
  const enabled = !desktop || capabilities.transports;
  const allowed = enabled && (desktop || (can("PluginService.Install") && can("PluginService.Offers")));
  const plugins = useLivePlugins(enabled ? api.list : async () => []);
  const offers = useAsync<Record<string, PluginOffer>>(() => allowed ? api.offers() : Promise.resolve({}), Number(allowed));
  const { reload: list } = plugins;
  const { reload: refresh } = offers;
  const check = useCallback(() => {
    if (!allowed) return;
    list();
    refresh();
  }, [allowed, list, refresh]);
  useEffect(() => {
    if (!allowed) return;
    const timer = window.setInterval(check, catalogueIntervalMs);
    return () => window.clearInterval(timer);
  }, [allowed, check]);

  // Offers also include new installs. Discard stale offers as soon as the installed version changes.
  const installed = (plugins.data ?? []).map((plugin) => {
    const offer = offers.data?.[plugin.id];
    return { plugin, offer: allowed && offer?.from && offer.from === plugin.version ? offer : undefined };
  });
  const updates = installed.flatMap(({ plugin, offer }) => offer ? [{ plugin, offer }] : []);
  return { target, desktop, plugins, offers, allowed, installed, updates, check };
}

export function usePluginUpdates() {
  const server = usePluginGroup("server");
  const client = usePluginGroup("client");
  const groups = [server, client].filter((group) => group.allowed);
  const count = groups.reduce((total, group) => total + group.updates.length, 0);
  return { server, client, groups, count };
}

export type PluginGroup = ReturnType<typeof usePluginGroup>;
export type PluginUpdates = ReturnType<typeof usePluginUpdates>;
