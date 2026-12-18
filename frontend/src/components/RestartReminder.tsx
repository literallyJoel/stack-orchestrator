import { useState } from "react";
import { RotateCw } from "lucide-react";
import { pluginsFor } from "@/lib/pluginTargets";
import { errorMessage } from "@/lib/format";
import { kind } from "@/lib/host";
import { useRestarts } from "@/lib/restarts";
import type { UIChange } from "@/plugins/placements";
import { Button } from "@/components/ui/button";
import { RailNotice } from "./RailNotice";

/**
 * Reminds the user of changes waiting on a restart, on every page, until they
 * restart or dismiss it: plugins restart in place, and the app reloads, which
 * loads plugins' new UI.
 */
export function RestartReminder({ uiChanges = [] }: { uiChanges?: UIChange[] }) {
  const { pending, forget, clear } = useRestarts();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [dismissed, setDismissed] = useState<string>();
  const signature = JSON.stringify(uiChanges);
  if (dismissed && dismissed !== signature) setDismissed(undefined);
  const changed = dismissed === signature ? [] : uiChanges;
  if (!pending.length && !changed.length) return null;

  const names = [...new Set([...pending, ...changed].map((r) => r.name))];
  const reloads = changed.length > 0 || pending.some((r) => r.kind === "app");
  const reloadPage = reloads && kind === "web";
  const action = reloadPage ? "Reload page" : reloads ? "Restart app" : "Restart";
  const progress = reloadPage ? "Reloading…" : "Restarting…";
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
    <RailNotice icon={<RotateCw size={14} />} title={reloadPage ? "Reload to apply" : "Restart to apply"} detail={<span title={names.join(", ")}>{names.join(", ")}</span>}
      dismissLabel="Dismiss the restart reminder" onDismiss={() => { clear(); setDismissed(signature); }}>
      <Button size="sm" disabled={busy} onClick={() => void restart()}>
        {busy ? progress : action}
      </Button>
      {error && <p role="alert" className="rail-notice-error">{error}</p>}
    </RailNotice>
  );
}
