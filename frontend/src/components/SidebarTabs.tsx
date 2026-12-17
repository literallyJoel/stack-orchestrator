import { useId } from "react";
import type { LucideIcon } from "lucide-react";
import { Settings2 } from "lucide-react";
import { TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useNavOrder } from "@/lib/navOrder";
import { useTabReorder } from "@/lib/useTabReorder";
import { PluginUpdateCount } from "./PluginUpdates";

/** A tab of the sidebar: `key` identifies it in the saved order; `value` is what selecting it shows. */
export type NavTab = { key: string; value: string; name: string; icon: LucideIcon; section?: string; accent?: string };

/** Settings is not reordered: it stays last, so it is always where the user expects it. */
export const settingsTab: NavTab = { key: "settings", value: "settings", name: "Settings", icon: Settings2, section: "settings" };

/**
 * The sidebar's tabs in the user's order (`defaultTabs`, without Settings, is
 * the order they have chosen nothing for), and how to change it.
 */
export function useSidebarNav(defaultTabs: NavTab[]) {
  const nav = useNavOrder(defaultTabs.map((t) => t.key));
  const byKey = new Map(defaultTabs.map((t) => [t.key, t]));
  const tabsOf = (keys: string[]) => keys.flatMap((key) => byKey.get(key) ?? []);
  const reorder = useTabReorder({ keys: nav.order, onMove: nav.moveTo, labelOf: (key) => byKey.get(key)?.name ?? key });
  return {
    ...nav,
    reorder,
    /** The tabs to draw, with one being dragged already in its new place. */
    tabs: tabsOf(reorder.shown),
    /** The tabs in their saved order. */
    ordered: tabsOf(nav.order),
  };
}

/**
 * The sidebar's tab list: the tabs the user can drag, or move with Alt and an
 * arrow key, then Settings. It belongs inside the sidebar's `Tabs`.
 */
export function SidebarTabList({ nav, running, pluginUpdates = 0 }: {
  nav: ReturnType<typeof useSidebarNav>; running: number; pluginUpdates?: number;
}) {
  const hint = useId();
  const { reorder } = nav;
  return (
    <>
      <TabsList className="app-tab-list" aria-label="Workspace sections" aria-describedby={hint}
        data-reordering={reorder.dragging ? "" : undefined} {...reorder.listProps}>
        {[...nav.tabs, settingsTab].map(({ key, value, name, icon: Icon, section, accent }) => (
          <TabsTrigger key={key} value={value} className="app-tab" data-section={section} data-accent={accent}
            data-dragging={reorder.dragging === key ? "" : undefined}
            {...(key === settingsTab.key ? {} : reorder.tabProps(key))}>
            <Icon aria-hidden="true" />
            {name}
            {key === "jobs" && running > 0 && (
              <span className="job-count" aria-label={`${running} running`}>{running}</span>
            )}
            {key === settingsTab.key && <PluginUpdateCount count={pluginUpdates} />}
            {key !== settingsTab.key && <span className="app-tab-grip" aria-hidden="true" />}
          </TabsTrigger>
        ))}
      </TabsList>
      <p id={hint} className="sr-only">Drag a section, or press Alt with an arrow key, to move it. Settings stays last.</p>
      <p role="status" aria-live="polite" className="sr-only">{reorder.announcement}</p>
    </>
  );
}
