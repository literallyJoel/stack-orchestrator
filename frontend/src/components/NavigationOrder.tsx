import { useLayoutEffect, useRef } from "react";
import type { LucideIcon } from "lucide-react";
import { ArrowDown, ArrowUp, ListOrdered, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { SettingsSection } from "@/components/ui/settings-section";

export type NavigationProps = {
  /** The sidebar's reorderable tabs, in order (Settings, which stays last, is not among them). */
  tabs: { key: string; name: string; icon: LucideIcon; accent?: string }[];
  onMove: (key: string, index: number) => void;
  onReset: () => void;
  /** Whether the order differs from the default. */
  custom: boolean;
};

/**
 * Settings' way to reorder the sidebar without dragging: a list with a move up
 * and a move down button on each row, and a reset. The sidebar's own tabs
 * can also be dragged, or moved with Alt and an arrow key.
 */
export function NavigationOrder({ tabs, onMove, onReset, custom }: NavigationProps) {
  const list = useRef<HTMLOListElement>(null);
  // A moved row keeps the focus on its button; at the end of the list, the other button gets it.
  const focus = useRef<{ key: string; direction: "up" | "down" } | null>(null);
  useLayoutEffect(() => {
    const target = focus.current;
    focus.current = null;
    if (!target) return;
    const row = [...(list.current?.children ?? [])].find((li) => (li as HTMLElement).dataset.key === target.key);
    const wanted = row?.querySelector<HTMLButtonElement>(`[data-move="${target.direction}"]`);
    (wanted && !wanted.disabled ? wanted : row?.querySelector<HTMLButtonElement>("button:not(:disabled)"))?.focus();
  }, [tabs.map((t) => t.key).join("\n")]); // eslint-disable-line react-hooks/exhaustive-deps

  const move = (key: string, index: number, direction: "up" | "down") => {
    focus.current = { key, direction };
    onMove(key, index);
  };

  return (
    <SettingsSection
      title="Navigation"
      description="The order of the sections in the sidebar. You can also drag them there, or press Alt with an arrow key on one. Settings always stays last."
      icon={ListOrdered}
      accent="purple"
      action={(
        <Button type="button" variant="outline" disabled={!custom} onClick={onReset}>
          <RotateCcw aria-hidden="true" />
          Reset to default
        </Button>
      )}
    >
      <ol ref={list} className="grid gap-2" aria-label="Sidebar sections">
        {tabs.map(({ key, name, icon: Icon }, i) => (
          <li key={key} data-key={key}
            className="flex min-h-11 items-center gap-3 rounded-[0.65rem] border border-outline bg-card px-3 py-1.5">
            <Icon size={16} aria-hidden="true" className="flex-none text-muted-foreground" />
            <span className="flex-1 truncate text-sm font-semibold">{name}</span>
            <Button type="button" variant="outline" size="icon" data-move="up" aria-label={`Move ${name} up`}
              disabled={i === 0} onClick={() => move(key, i - 1, "up")}>
              <ArrowUp aria-hidden="true" />
            </Button>
            <Button type="button" variant="outline" size="icon" data-move="down" aria-label={`Move ${name} down`}
              disabled={i === tabs.length - 1} onClick={() => move(key, i + 1, "down")}>
              <ArrowDown aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ol>
    </SettingsSection>
  );
}
