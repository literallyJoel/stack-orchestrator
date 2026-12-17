import { Badge } from "/sdk/bandstand/badge.js";

export default function AgentBadge({ overlay }) {
  const agent = overlay.annotations["agents.createdBy"];
  return agent ? <Badge variant="outline" title={`Created by ${agent}`}>{agent}</Badge> : null;
}
