import { useState } from "react";
import { can, useJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { rollBack } from "./actions.jsx";
import { usePhases } from "./hooks.js";
import "./style.css";

const outcomeTones = { running: "teal", succeeded: "positive", failed: "destructive", cancelled: "neutral" };
const phaseTones = { running: "teal", passed: "positive", refused: "destructive" };
const phaseNames = {
  "swap.beforeSwitch": "Before the switch",
  "swap.started": "New containers started",
  "swap.healthy": "New containers healthy",
  "swap.afterSwitch": "After the switch",
  "swap.stopped": "Old containers stopped",
};

export function OutcomeBadge({ status }) {
  return <StatusBadge tone={outcomeTones[status]}>{status}</StatusBadge>;
}

/** What a rollout or rollback put the stack on, such as "main" or "the earlier images". */
export function versionOf(rollout) {
  return rollout.ref || (rollout.kind === "rollback" ? "the earlier images" : "an unnamed ref");
}

export const when = (time) => new Date(time).toLocaleString();

function canRollBack(status) {
  return !status.running && Object.keys(status.current?.previous ?? {}).length > 0;
}

export function RollbackButton({ stackId, status, onDone }) {
  const [busy, setBusy] = useState(false);
  if (!can("deploy.Rollback")) return null;
  const start = async () => {
    setBusy(true);
    try {
      await rollBack(stackId);
      onDone();
    } finally {
      setBusy(false);
    }
  };
  return (
    <Button size="sm" variant="outline" disabled={busy || !canRollBack(status)} onClick={() => void start()}>
      {busy ? "Rolling back…" : "Rollback"}
    </Button>
  );
}

/**
 * The stack's rollout in progress: the phases of its swaps with what the gates
 * answered, as they happen, and the end of the job's log, which is all there
 * is to follow for a stack with nothing running to swap.
 */
export function RolloutView({ stackId, rollout }) {
  const phases = usePhases(stackId, rollout.job);
  const { lines } = useJob(rollout.job);
  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-md border p-3 wrap-anywhere">
      <div className="flex items-center gap-2">
        <OutcomeBadge status="running" />
        <span>
          {rollout.kind === "rollback" ? "Rolling back" : `Deploying ${versionOf(rollout)}`}, started {when(rollout.startedAt)}
        </span>
      </div>
      {phases.length > 0 && (
        <ol aria-label="Phases" className="flex flex-col gap-1">
          {phases.map((p) => (
            <li key={`${p.service}/${p.point}`} className="flex flex-wrap items-center gap-2">
              <StatusBadge tone={phaseTones[p.status]}>{p.status}</StatusBadge>
              <span>
                {p.service}: {phaseNames[p.point] ?? p.point}
              </span>
              {p.reason && <span className="text-destructive">{p.reason}</span>}
            </li>
          ))}
        </ol>
      )}
      {lines.length > 0 && <pre className="overflow-x-auto font-mono text-xs text-muted-foreground">{lines.slice(-5).join("\n")}</pre>}
    </div>
  );
}
