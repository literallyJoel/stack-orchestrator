import { useState } from "react";
import { Menu } from "@base-ui/react/menu";
import { Check, ChevronsUpDown, Eye, FolderGit2, Layers, Undo2 } from "lucide-react";
import { api, type SettingsView } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { timeAgo } from "@/lib/format";
import { useInlineJob } from "@/lib/inlineJob";
import { can } from "@/lib/host";
import { Button } from "@/components/ui/button";
import { EndTemporaryOverlayButton, TemporaryOverlayDialog } from "./TemporaryOverlay";

const recentLimit = 8;

const itemClass = "flex cursor-pointer items-center gap-2 rounded px-2.5 py-1.5 outline-none data-highlighted:bg-accent data-highlighted:text-accent-foreground data-disabled:cursor-default data-disabled:opacity-60";

export function runLabel(overlayId: string) {
  return overlayId || "Main checkouts";
}

/** Chooses what the active stack runs from: the main checkouts or one overlay. */
export function RunSwitcher({ settings, onShowOverlays }: { settings: SettingsView; onShowOverlays: () => void }) {
  const { watchJob } = useActions();
  const launch = useInlineJob();
  const active = settings.activeOverlayId;
  const previous = settings.previousOverlayId;
  // A temporary overlay is listed only while it runs, since it ends with its worktrees.
  const temporary = settings.overlays.find((overlay) => overlay.id === active && overlay.temporary);
  const saved = settings.overlays.filter((overlay) => !overlay.temporary);
  const recent = saved.slice(0, recentLimit);
  const [pending, setPending] = useState("");
  const [temporaryOpen, setTemporaryOpen] = useState(false);

  const use = async (id: string) => {
    setPending(id);
    const job = await launch.run(() => api.useOverlay(id));
    if (job) watchJob(job.id, { title: `Switch to ${runLabel(id)}`, description: "The stack now runs from it" });
  };

  return (
    <div className="run-switcher">
      <Menu.Root modal={false}>
        <Menu.Trigger render={<Button variant="outline" size="sm" className="run-switcher-trigger" disabled={launch.running} />}>
          {active ? <Layers aria-hidden="true" /> : <FolderGit2 aria-hidden="true" />}
          <span className="grid min-w-0 text-left">
            <span className="run-switcher-label">{launch.running ? "Switching to" : temporary ? "Temporary overlay" : "Running from"}</span>
            <span className="truncate">{runLabel(launch.running ? pending : active)}</span>
          </span>
          <ChevronsUpDown className="ml-auto" aria-hidden="true" />
        </Menu.Trigger>
        <Menu.Portal>
          <Menu.Positioner sideOffset={5} align="start" className="z-50">
            <Menu.Popup className="run-switcher-menu min-w-56 max-w-80 rounded-md border bg-popover p-1 text-sm text-popover-foreground shadow-md">
              {previous != null && (
                <>
                  <Menu.Item className={itemClass} onClick={() => void use(previous)}>
                    <Undo2 aria-hidden="true" className="size-4" />
                    <span className="truncate">Back to {runLabel(previous)}</span>
                  </Menu.Item>
                  <Menu.Separator className="my-1 h-px bg-border" />
                </>
              )}
              <Menu.Item className={itemClass} disabled={!active} onClick={() => void use("")}>
                <FolderGit2 aria-hidden="true" className="size-4" />
                <span className="flex-1">Main checkouts</span>
                {!active && <Check aria-label="Current" className="size-4" />}
              </Menu.Item>
              {recent.length > 0 && (
                <Menu.Group>
                  <Menu.GroupLabel className="px-2.5 pt-2 pb-1 text-xs font-semibold text-muted-foreground">Overlays</Menu.GroupLabel>
                  {recent.map((overlay) => (
                    <Menu.Item key={overlay.id} className={itemClass} onClick={() => void use(overlay.id)}>
                      <Layers aria-hidden="true" className="size-4" />
                      <span className="min-w-0 flex-1 truncate">{overlay.id}</span>
                      {overlay.id === active
                        ? <Check aria-label="Current" className="size-4" />
                        : overlay.lastActive > 0 && <span className="text-xs text-muted-foreground">{timeAgo(overlay.lastActive)}</span>}
                    </Menu.Item>
                  ))}
                </Menu.Group>
              )}
              <Menu.Separator className="my-1 h-px bg-border" />
              {!temporary && can("OverlayService.StartTemporary") && (
                <Menu.Item className={itemClass} onClick={() => setTemporaryOpen(true)}>
                  <Eye aria-hidden="true" className="size-4" />
                  New temporary overlay…
                </Menu.Item>
              )}
              <Menu.Item className={itemClass} onClick={onShowOverlays}>
                {saved.length > recent.length ? `All ${saved.length} overlays…` : "Manage overlays…"}
              </Menu.Item>
            </Menu.Popup>
          </Menu.Positioner>
        </Menu.Portal>
      </Menu.Root>
      {temporary && !launch.running && <EndTemporaryOverlayButton id={temporary.id} returnTo={temporary.returnTo ?? ""} active />}
      {can("OverlayService.StartTemporary") && <TemporaryOverlayDialog open={temporaryOpen} onOpenChange={setTemporaryOpen} />}
      {launch.error && <p role="alert" className="text-xs text-destructive [overflow-wrap:anywhere]">{launch.error}</p>}
    </div>
  );
}
