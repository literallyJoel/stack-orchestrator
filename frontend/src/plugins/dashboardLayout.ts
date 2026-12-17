import { useEffect, useState } from "react";
import { readJSONPreference, stringList, writePreference } from "@/lib/preferences";
import { applyOrder, moveKey } from "@/lib/order";
import { useServerKey } from "@/lib/serverConnection";

// Each browser stores its own per-server layout using stable card and placement IDs.
export const dashboardLayoutKey = "orchestrator:dashboard-layout";

export type CardSize = 1 | 2;

export type Layout = {
  compact?: boolean;
  /** Card keys in the viewer's order; keys of cards that are not there now keep their place. */
  order: string[];
  /** Keys of the cards the viewer hid. */
  hidden: string[];
  /** The columns the viewer chose, for the cards where it differs from the card's own. */
  size: Record<string, CardSize>;
};

const empty = (): Layout => ({ order: [], hidden: [], size: {} });
const isEmpty = (layout: Layout) => !layout.compact && layout.order.length === 0 && layout.hidden.length === 0 && Object.keys(layout.size).length === 0;

function read(storageKey: string): Layout {
  const saved = readJSONPreference(storageKey);
  if (!saved || typeof saved !== "object") return empty();
  const { order, hidden, size, compact } = saved as Record<string, unknown>;
  const sizes = size && typeof size === "object" ? Object.entries(size) : [];
  return {
    compact: compact === true || undefined,
    order: stringList(order),
    hidden: stringList(hidden),
    size: Object.fromEntries(sizes.filter(([, n]) => n === 1 || n === 2)),
  };
}

/** A card the dashboard can draw: its key, and the columns it takes by default. */
export type CardDefault = { key: string; columns: CardSize };

export type ArrangedCard = {
  key: string;
  hidden: boolean;
  /** The columns it takes: the viewer's choice, else the card's own. */
  columns: CardSize;
  /** Whether the viewer's choice differs from the card's own. */
  resized: boolean;
};

/** The cards in the viewer's order, with what they chose for each. A new card goes after the one before it by default. */
function arrange(cards: CardDefault[], layout: Layout): ArrangedCard[] {
  const byKey = new Map(cards.map((card) => [card.key, card]));
  return applyOrder(cards.map((card) => card.key), layout.order).map((key) => {
    const own = byKey.get(key)!.columns;
    const chosen = layout.size[key];
    return { key, hidden: layout.hidden.includes(key), columns: chosen ?? own, resized: chosen !== undefined && chosen !== own };
  });
}

/**
 * The viewer's arrangement of `cards`, the cards the dashboard has now in
 * their default order, and how to change it. Every change is saved.
 */
export function useDashboardLayout(cards: CardDefault[]) {
  const storageKey = useServerKey(dashboardLayoutKey);
  const [current, setCurrent] = useState(() => ({ storageKey, layout: read(storageKey), edited: false }));
  if (current.storageKey !== storageKey) {
    setCurrent({ storageKey, layout: read(storageKey), edited: false });
  }
  useEffect(() => {
    if (!current.edited) return;
    writePreference(current.storageKey, isEmpty(current.layout) ? null : JSON.stringify(current.layout));
  }, [current]);

  const keys = cards.map((card) => card.key);
  const arranged = arrange(cards, current.layout);
  const change = (update: (layout: Layout) => Layout) => {
    setCurrent((before) => ({ storageKey, layout: update(before.layout), edited: true }));
  };

  return {
    arranged,
    compact: !!current.layout.compact,
    toggleCompact: () => change((layout) => ({ ...layout, compact: !layout.compact || undefined })),
    /** Whether the viewer has changed anything from the default layout. */
    custom: !isEmpty(current.layout),
    moveTo: (key: string, index: number) => change((layout) => ({ ...layout, order: moveKey(keys, layout.order, key, index) })),
    setHidden: (key: string, hidden: boolean) => change((layout) => ({
      ...layout,
      hidden: hidden ? [...new Set([...layout.hidden, key])] : layout.hidden.filter((k) => k !== key),
    })),
    setSize: (key: string, size: CardSize) => change((layout) => {
      const own = cards.find((card) => card.key === key)?.columns;
      const { [key]: _, ...rest } = layout.size;
      return { ...layout, size: size === own ? rest : { ...rest, [key]: size } };
    }),
    reset: () => change(empty),
  };
}
