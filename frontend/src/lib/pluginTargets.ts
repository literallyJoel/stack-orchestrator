import { clientPluginApi, pluginApi, type PluginGroupApi } from "./api";

export type PluginTarget = "server" | "client";

export function pluginsFor(target: PluginTarget): PluginGroupApi {
  return target === "client" ? clientPluginApi : pluginApi;
}
