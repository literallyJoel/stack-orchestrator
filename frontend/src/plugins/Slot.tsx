import { Suspense, type ReactNode } from "react";
import { Popover } from "@base-ui/react/popover";
import { Ellipsis } from "lucide-react";
import type { SlotProps } from "@/sdk";
import { Button } from "@/components/ui/button";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { pluginComponent } from "./loader";
import { PluginIdContext, placementKey, usePlacements, type Placed } from "./placements";

/**
 * Draws a plugin's component inside a data-plugin container, which its
 * styles are scoped to, with its own error boundary.
 */
export function Placement({ placement, props }: { placement: Placed; props: object }) {
  const Component = pluginComponent(placement);
  return (
    <PluginScope plugin={placement.plugin} label={placement.label}>
      <Suspense fallback={null}>
        <Component {...props} />
      </Suspense>
    </PluginScope>
  );
}

/** A plugin's content: its style scope, and an inline error with label when it throws. */
export function PluginScope({ plugin, label, children }: { plugin?: string; label: string; children: ReactNode }) {
  const content = (
    <div data-plugin={plugin} className="contents">
      <ErrorBoundary fallback={(error) => (
        <span role="alert" className="text-xs text-destructive [overflow-wrap:anywhere]">{label}: {error.message}</span>
      )}>
        {children}
      </ErrorBoundary>
    </div>
  );
  // Content with no plugin of its own, such as a dashboard card's, keeps the plugin around it.
  return plugin ? <PluginIdContext.Provider value={plugin}>{content}</PluginIdContext.Provider> : content;
}

/**
 * Draws the placements of a plugin-defined slot, <owner>.<name>, for the
 * owner's UI: every plugin's, or only plugin's when it is given.
 */
export function PluginSlot({ name, plugin, props }: { name: string; plugin?: string; props: object }) {
  return usePlacements(name)
    .filter((p) => !plugin || p.plugin === plugin)
    .map((p) => <Placement key={placementKey(p)} placement={p} props={props} />);
}

type ItemSlot = "repo.actions" | "worktree.actions" | "overlay.actions" | "service.actions" | "stack.actions" | "overlay.badges";

/**
 * Draws the placements of an item's slot, such as overlay.actions: in the
 * item's row, or for a *.actions placement with display "menu", in a ⋯ menu.
 */
export function Slot<N extends ItemSlot>({ name, item }: { name: N; item: SlotProps[N][keyof SlotProps[N]] }) {
  const placements = usePlacements(name);
  // The prop is named after the item: overlay.badges passes { overlay }.
  const props = { [name.split(".")[0]]: item };
  const draw = (p: Placed) => <Placement key={placementKey(p)} placement={p} props={props} />;
  const menu = placements.filter((p) => p.display === "menu");
  return (
    <>
      {placements.filter((p) => p.display !== "menu").map(draw)}
      {menu.length > 0 && (
        <Popover.Root>
          <Popover.Trigger render={<Button size="icon-sm" variant="ghost" aria-label="More actions" title="More actions" />}>
            <Ellipsis aria-hidden="true" />
          </Popover.Trigger>
          <Popover.Portal>
            <Popover.Positioner sideOffset={5} align="end" className="z-50">
              <Popover.Popup className="grid min-w-40 rounded-md border bg-popover p-1 text-sm text-popover-foreground shadow-md">
                {menu.map(draw)}
              </Popover.Popup>
            </Popover.Positioner>
          </Popover.Portal>
        </Popover.Root>
      )}
    </>
  );
}
