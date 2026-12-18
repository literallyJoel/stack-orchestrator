import { useContext } from "react";
import { navigate } from "./navigation";
import { PluginsContext, usePlacements } from "./placements";

export function useServiceLogViewer(stack: string) {
  const plugins = useContext(PluginsContext);
  const pages = usePlacements("page");
  const viewer = usePlacements("service.logs").find((candidate) =>
    pages.some((p) => p.plugin === candidate.plugin && p.id === candidate.page) &&
    plugins.some((p) => p.id === candidate.plugin && p.enabled && p.state === "running" && !p.message),
  );
  if (!viewer) return;
  return (service: string) => navigate({ page: viewer.plugin + "." + viewer.page, params: { stack, service } });
}
