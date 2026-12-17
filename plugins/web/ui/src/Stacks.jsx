import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { Empty, Loaded } from "./parts.jsx";

/** Every stack of the workspace in one line: how many of its services run, and how many containers are in trouble. */
export function StacksCard({ stacks }) {
  return (
    <Loaded title="All stacks" value={stacks}>
      {stacks && stacks.length === 0 ? (
        <Empty>No stacks yet.</Empty>
      ) : stacks && (
        <ul className="m-0 grid list-none gap-2 p-0">
          {stacks.map((stack) => (
            <li key={stack.id} data-stack={stack.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="min-w-0 flex-1 truncate font-medium">{stack.name || stack.id}</span>
              {stack.active && <StatusBadge tone="teal">Active</StatusBadge>}
              <span className="tabular-nums text-muted-foreground">
                {stack.containers === 0 ? "Stopped" : `${stack.running}/${stack.total} running`}
              </span>
              {stack.unhealthy > 0 && <StatusBadge tone="destructive">{stack.unhealthy} unhealthy</StatusBadge>}
            </li>
          ))}
        </ul>
      )}
    </Loaded>
  );
}
