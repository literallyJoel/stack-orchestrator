import { Badge } from "/sdk/bandstand/badge.js";

export default function ThreadBadge({ overlay }) {
  return overlay.annotations["t3.thread"] ? <Badge variant="outline">T3 thread</Badge> : null;
}
