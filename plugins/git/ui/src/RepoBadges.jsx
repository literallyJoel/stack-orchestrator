import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import { useOverview } from "./hooks.js";
import "./style.css";

export default function RepoBadges({ repo }) {
  const { data } = useOverview();
  const stashes = data?.find((r) => r.name === repo.name)?.stashes;
  if (!stashes) return null;
  return <StatusBadge tone="neutral">{plural(stashes, "stash", "stashes")}</StatusBadge>;
}
