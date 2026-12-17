import type { StackItem } from "@/sdk";
import { Placement } from "./Slot";
import { placementKey, usePlacements } from "./placements";

/**
 * Draws the dashboard.card placements as cells of the dashboard's grid: its
 * cards span the grid's two columns when their placement asks for 2 columns.
 */
export function DashboardCards({ stack }: { stack: StackItem }) {
  return usePlacements("dashboard.card").map((p) => (
    <div key={placementKey(p)} className={p.columns === 2 ? "min-w-0 lg:col-span-2" : "min-w-0"}>
      <Placement placement={p} props={{ stack }} />
    </div>
  ));
}
