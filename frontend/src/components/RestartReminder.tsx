import { useState } from "react";
import { RotateCw, X } from "lucide-react";
import { pluginsFor } from "@/lib/pluginTargets";
import { errorMessage } from "@/lib/format";
import { useRestarts } from "@/lib/restarts";
import { Button } from "@/components/ui/button";

/**
 * Reminds the user of changes waiting on a restart, on every page, until they
 * restart or dismiss it: plugins restart in place, and the app reloads, which
 * loads plugins' new UI.
 */
export function RestartReminder() {
  const { pending, forget, clear } = useRestarts();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  if (pending.length === 0) return null;

  const names = [...new Set(pending.map((r) => r.name))];
  const reloads = pending.some((r) => r.kind === "app");
  const restart = async () => {
    setBusy(true);
    setError(undefined);
    try {
      for (const r of pending) {
        if (r.kind !== "plugin") continue;
        await pluginsFor(r.group).restart(r.plugin);
        forget(r);
      }
      if (reloads) window.location.reload();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div role="status" className="restart-reminder">
      <span className="restart-reminder-icon" aria-hidden="true"><RotateCw size={14} /></span>
      <div className="restart-reminder-text">
        <span className="restart-reminder-title">Restart to apply</span>
        <span className="restart-reminder-names" title={names.join(", ")}>{names.join(", ")}</span>
      </div>
      <button type="button" className="restart-reminder-dismiss" aria-label="Dismiss the restart reminder" onClick={clear}>
        <X size={14} aria-hidden="true" />
      </button>
      <Button size="sm" className="restart-reminder-action" disabled={busy} onClick={() => void restart()}>
        {busy ? "Restarting…" : reloads ? "Restart app" : "Restart"}
      </Button>
      {error && <p role="alert" className="restart-reminder-error">{error}</p>}
    </div>
  );
}
