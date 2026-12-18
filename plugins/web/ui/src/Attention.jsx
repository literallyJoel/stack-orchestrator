import { navigate, useAttention, useCanNavigate } from "@stack-orchestrator/ui-sdk";
import { Card } from "/sdk/bandstand/card.js";
import { canCleanUp, openCleanUp } from "./Disk.jsx";
import { CircleCheck, Info, OctagonAlert, TriangleAlert } from "./icons.jsx";
import { Waiting } from "./parts.jsx";

// Each severity differs in shape and word as well as colour.
const severities = {
  critical: {
    name: "Critical", Icon: OctagonAlert,
    row: "border-destructive bg-destructive/10", icon: "text-destructive",
  },
  warning: {
    name: "Warning", Icon: TriangleAlert,
    row: "border-sun bg-sun/25", icon: "text-foreground",
  },
  info: {
    name: "Info", Icon: Info,
    row: "border-teal bg-teal/20", icon: "text-foreground",
  },
};
const order = ["critical", "warning", "info"];

/** The items most severe first, in the order given within a severity. */
export function bySeverity(items) {
  const rank = (item) => {
    const i = order.indexOf(item.severity);
    return i < 0 ? order.length : i;
  };
  return items.toSorted((a, b) => rank(a) - rank(b));
}

// Where a target's screen is, if the app has one. A host or Docker problem has none.
function destination(target) {
  switch (target.kind) {
    case "service":
    case "stack":
    case "endpoint":
      return { page: "stack", label: "Open stack" };
    case "job":
      return { page: "jobs", params: target.id ? { job: target.id } : undefined, label: "Open job" };
    default:
      return undefined;
  }
}

// What to do about an item: Docker's unused space is cleaned up from here,
// and anything else is looked at on its screen.
function action(item, canNavigate) {
  if (item.kind === "docker-space") return canCleanUp() ? { label: "Clean up…", run: openCleanUp } : undefined;
  const to = canNavigate ? destination(item.target ?? {}) : undefined;
  return to && { label: to.label, run: () => navigate({ page: to.page, params: to.params }) };
}

function Item({ item, canNavigate }) {
  const style = severities[item.severity] ?? severities.info;
  const act = action(item, canNavigate);
  return (
    <li className={`flex items-start gap-2 rounded-md border-l-4 px-2 py-1.5 ${style.row}`} data-severity={item.severity}>
      <style.Icon className={`mt-0.5 size-4 flex-none ${style.icon}`} />
      <span className="min-w-0 flex-1">
        <span className="sr-only">{style.name}: </span>
        {item.message}
      </span>
      {act && (
        <button type="button" onClick={() => void act.run()}
          className="dashboard-link flex-none cursor-pointer rounded-sm px-1 text-foreground underline underline-offset-2 hover:bg-muted">
          {act.label}
        </button>
      )}
    </li>
  );
}

/**
 * What needs a person's attention, the most severe first. With nothing wrong it
 * is one quiet line, so its place stays where the viewer put it.
 */
export function AttentionCard() {
  const items = useAttention();
  const canNavigate = useCanNavigate();
  if (items === undefined) {
    return <Card size="sm" className="px-3"><Waiting value={items} text="Checking what needs attention…" /></Card>;
  }
  if (items.length === 0) {
    return (
      <Card size="sm" className="px-3 py-2.5!">
        <p role="status" className="m-0 flex items-center gap-2 text-muted-foreground">
          <CircleCheck className="size-4 flex-none text-positive" /> All good. Nothing needs attention.
        </p>
      </Card>
    );
  }
  const worst = bySeverity(items)[0].severity;
  return (
    <Card size="sm" className={`px-3 py-2.5! ${worst === "critical" ? "border-destructive" : ""}`}>
      <section aria-label="Needs attention" className="grid gap-2">
        <h2 className="m-0 text-xs font-semibold">Needs attention ({items.length})</h2>
        <ul className="m-0 grid list-none gap-1.5 p-0">
          {bySeverity(items).map((item) => <Item key={item.id} item={item} canNavigate={canNavigate} />)}
        </ul>
      </section>
    </Card>
  );
}
