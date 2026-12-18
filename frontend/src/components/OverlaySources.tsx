import { useState } from "react";
import { ArrowLeft } from "lucide-react";
import type { OverlaySource } from "@/sdk";
import { can } from "@/lib/host";
import { Placement } from "@/plugins/Slot";
import { placementKey, usePlacements } from "@/plugins/placements";
import { Button } from "@/components/ui/button";

/**
 * The overlay.source placements, such as a plugin's "Branch set": a button
 * for each, which draws its component in place. What it picks fills in the
 * dialog's repos and branches, to check before starting.
 */
export function OverlaySources({ onPick }: { onPick: (source: OverlaySource) => void }) {
  const placements = usePlacements("overlay.source").filter((p) => !p.method || can(p.method));
  const [openKey, setOpenKey] = useState("");
  const open = placements.find((p) => placementKey(p) === openKey);
  if (placements.length === 0) return null;
  if (open) {
    const pick = (source: OverlaySource) => {
      setOpenKey("");
      onPick(source);
    };
    return (
      <section aria-label={open.label} className="flex flex-col gap-3 rounded-md border p-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-medium">{open.label}</h3>
          <Button type="button" variant="ghost" size="sm" onClick={() => setOpenKey("")}>
            <ArrowLeft aria-hidden="true" />Back
          </Button>
        </div>
        <Placement placement={open} props={{ onPick: pick }} />
      </section>
    );
  }
  return (
    <div role="group" aria-label="Start from" className="flex flex-wrap items-center gap-2">
      <span className="text-xs text-muted-foreground">Start from</span>
      {placements.map((p) => (
        <Button key={placementKey(p)} type="button" variant="outline" size="sm" onClick={() => setOpenKey(placementKey(p))}>
          {p.label.replace(/(?:…|\.\.\.)$/, "")}…
        </Button>
      ))}
    </div>
  );
}
