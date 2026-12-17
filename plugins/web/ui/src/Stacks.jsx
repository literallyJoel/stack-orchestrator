import { can } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { Empty, Loaded } from "./parts.jsx";

// The workspace overview and live services are sampled independently. Count
// a service only once while a Blue-green swap has both replicas running.
function serviceCount(stack, rows) {
  const containers = rows ? rows.length : stack.containers;
  if (containers === 0) return "Stopped";
  const running = rows ? new Set(rows.filter((r) => r.running).map((r) => r.service)).size : stack.running;
  return `${running}/${Math.max(running, stack.total)} running`;
}

export function StacksCard({ stacks, activeStackId, activeRows, dockerUnavailable }) {
  // The live sample can arrive before the monitor's first workspace overview.
  const waiting = activeStackId && stacks?.length === 0;
  return (
    <Loaded title="All stacks" value={waiting ? undefined : stacks}>
      {stacks && stacks.length === 0 ? (
        <Empty>No stacks yet.</Empty>
      ) : stacks && (
        <ul className="dashboard-list m-0 grid grid-cols-1 list-none gap-2 p-0">
          {stacks.map((stack) => (
            <li key={stack.id} data-stack={stack.id} className="flex min-h-5 flex-wrap items-center gap-x-2 gap-y-1">
              <span className="truncate font-medium" title={stack.name || stack.id}>{stack.name || stack.id}</span>
              {stack.id === activeStackId && <StatusBadge tone="teal">Active</StatusBadge>}
              {!dockerUnavailable && stack.unhealthy > 0 && <StatusBadge tone="destructive">{stack.unhealthy} unhealthy</StatusBadge>}
              <span className="ml-auto tabular-nums text-muted-foreground">
                {dockerUnavailable ? "Unavailable" : serviceCount(stack, stack.id === activeStackId ? activeRows : undefined)}
              </span>
            </li>
          ))}
        </ul>
      )}
      {activeStackId === "" && can("SettingsService.SetActiveStack") && (
        <Empty>Choose a stack in Settings → Workspace to see its services.</Empty>
      )}
    </Loaded>
  );
}
