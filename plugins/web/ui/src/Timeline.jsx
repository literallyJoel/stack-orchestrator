import { useState } from "react";
import { useActivity } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { ago } from "@stack-orchestrator/plugin-ui/format.js";
import { useNow } from "./hooks.js";
import { ArrowUp, CircleAlert, CircleCheck, Dot, Heart, Layers, Play, Restart, Server, Square, Undo, Zap } from "./icons.jsx";
import { Empty, Loaded } from "./parts.jsx";

const initialCount = 5;
const pageSize = 12;
const fetched = 100;

const tones = {
  error: "text-destructive",
  warning: "text-foreground",
  success: "text-positive",
  info: "text-muted-foreground",
};
const severityNames = { error: "Error", warning: "Warning", success: "Done" };

/** The icon of an activity item: what happened, from its kind and, for a finished job, how it ended. */
export function iconOf(item) {
  const [group, event] = item.kind.split(".");
  switch (group) {
    case "job":
      if (event === "started") return Play;
      return item.status === "failed" ? CircleAlert : item.status === "cancelled" ? Square : CircleCheck;
    case "deploy":
      return ArrowUp;
    case "rollback":
      return Undo;
    case "container":
      return { restarted: Restart, oom: Zap, exited: Square, unhealthy: Heart, healthy: Heart }[event] ?? Dot;
    case "overlay":
    case "stack":
      return Layers;
    case "docker":
      return Server;
    default:
      return Dot;
  }
}

/** An item that stands for several (a container's restarts) says since when. */
function sinceOf(item) {
  if (!item.count || item.count < 2 || !item.since) return "";
  return ` since ${new Date(item.since).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`;
}

function Row({ item, now }) {
  const Icon = iconOf(item);
  return (
    <li className="flex items-center gap-2" data-kind={item.kind}>
      <Icon className={`size-4 flex-none ${tones[item.severity] ?? tones.info}`} />
      <span className="min-w-0 flex-1">
        {severityNames[item.severity] && <span className="sr-only">{severityNames[item.severity]}: </span>}
        {item.message}
        {sinceOf(item)}
      </span>
      <time dateTime={item.time} title={new Date(item.time).toLocaleString()} className="flex-none whitespace-nowrap tabular-nums text-muted-foreground">
        {ago(item.time, now)}
      </time>
    </li>
  );
}

/** What has happened, newest first: jobs, deploys and rollbacks, restarts and health changes, overlay switches. New items arrive as they happen. */
export function TimelineCard() {
  const items = useActivity(fetched);
  const now = useNow();
  const [shown, setShown] = useState(initialCount);
  return (
    <Loaded title="Activity" value={items}>
      {items && items.length === 0 ? (
        <Empty>Nothing has happened since the server started.</Empty>
      ) : items && (
        <>
          <ol aria-label="Recent activity" className="dashboard-list m-0 grid grid-cols-1 list-none gap-2 p-0">
            {items.slice(0, shown).map((item) => <Row key={item.id} item={item} now={now} />)}
          </ol>
          {items.length > initialCount && (
            <div className="dashboard-link flex gap-2">
              {shown < items.length && (
                <Button size="sm" variant="outline" onClick={() => setShown((n) => n + pageSize)}>
                  Show more ({items.length - shown})
                </Button>
              )}
              {shown > initialCount && <Button size="sm" variant="ghost" onClick={() => setShown(initialCount)}>Show less</Button>}
            </div>
          )}
        </>
      )}
    </Loaded>
  );
}
