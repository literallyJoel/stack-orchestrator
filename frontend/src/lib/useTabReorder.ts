import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { moved } from "./order";

// Alt with an arrow moves a tab: up and left towards the first, down and right towards the last,
// whichever way the tabs are laid out (a column beside the page, or a grid above it).
const steps: Record<string, number> = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 };
// How far the pointer travels before a press on a tab is a drag, not a click.
const dragDistance = 6;

/**
 * Lets the user reorder a list of tabs by dragging them with a mouse or pen
 * (drawn live: the others make way) or by pressing Alt and an arrow key on a
 * focused tab. It uses pointer events, not HTML drag and drop, which WebKitGTK
 * does not deliver reliably. Touch is left to scroll the page as it would;
 * Settings has buttons for it.
 *
 * `keys` are the movable tabs in order. The caller gives each tab
 * `tabProps(key)` and the tab list `listProps`, draws the tabs in `shown`
 * order, and renders `announcement` in a live region.
 */
export function useTabReorder({ keys, onMove, labelOf }: {
  keys: string[];
  onMove: (key: string, index: number) => void;
  labelOf: (key: string) => string;
}) {
  const listRef = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<{ key: string; to: number } | null>(null);
  const [announcement, setAnnouncement] = useState("");
  const refocus = useRef<string | null>(null);
  const swallowClick = useRef(false);
  const stopDragging = useRef<(() => void) | null>(null);
  const latest = useRef({ keys, onMove, labelOf });
  useLayoutEffect(() => {
    latest.current = { keys, onMove, labelOf };
  });

  // A tab moved with the keyboard keeps the focus it had.
  useLayoutEffect(() => {
    const key = refocus.current;
    refocus.current = null;
    if (key) listRef.current?.querySelectorAll<HTMLElement>("[data-nav-key]").forEach((tab) => tab.dataset.navKey === key && tab.focus());
  });

  useEffect(() => () => stopDragging.current?.(), []);

  const shown = drag ? moved(keys, drag.key, drag.to) : keys;

  const press = (key: string) => (event: React.PointerEvent) => {
    if (event.button !== 0 || event.pointerType === "touch") return;
    stopDragging.current?.();
    const start = { x: event.clientX, y: event.clientY };
    let to = latest.current.keys.indexOf(key);
    let dragging = false;

    const move = (e: PointerEvent) => {
      if (!dragging && Math.hypot(e.clientX - start.x, e.clientY - start.y) < dragDistance) return;
      dragging = true;
      const tabs = [...(listRef.current?.querySelectorAll<HTMLElement>("[data-nav-key]") ?? [])];
      // The tab under the pointer is where the dragged one goes; between tabs it stays where it was.
      const over = tabs.findIndex((tab) => {
        const r = tab.getBoundingClientRect();
        return e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
      });
      if (over >= 0) to = over;
      setDrag({ key, to });
    };
    const finish = (commit: boolean) => {
      stopDragging.current?.();
      if (!dragging) return;
      // The click that ends the drag must not open the tab.
      swallowClick.current = true;
      setTimeout(() => { swallowClick.current = false; }, 0);
      setDrag(null);
      const before = latest.current.keys.indexOf(key);
      if (commit && to !== before) {
        latest.current.onMove(key, to);
        setAnnouncement(`${latest.current.labelOf(key)} moved to position ${to + 1} of ${latest.current.keys.length}`);
      }
    };
    const up = () => finish(true);
    const cancel = () => finish(false);
    const escape = (e: KeyboardEvent) => e.key === "Escape" && finish(false);
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", escape);
    stopDragging.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", escape);
      stopDragging.current = null;
    };
  };

  const onKeyDownCapture = (event: React.KeyboardEvent) => {
    const step = steps[event.key];
    const key = (event.target as HTMLElement).closest("[data-nav-key]")?.getAttribute("data-nav-key");
    if (!step || !key || !event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    // Not the tabs' own arrow keys, nor the browser's Alt+Left to go back.
    event.preventDefault();
    event.stopPropagation();
    const from = keys.indexOf(key);
    const to = from + step;
    const name = labelOf(key);
    if (to < 0 || to >= keys.length) {
      setAnnouncement(`${name} is already ${to < 0 ? "first" : "last"}`);
      return;
    }
    refocus.current = key;
    onMove(key, to);
    setAnnouncement(`${name} moved to position ${to + 1} of ${keys.length}`);
  };

  const onClickCapture = (event: React.MouseEvent) => {
    if (!swallowClick.current) return;
    swallowClick.current = false;
    event.preventDefault();
    event.stopPropagation();
  };

  return {
    /** The keys in the order to draw them, with the dragged tab already in its new place. */
    shown,
    dragging: drag?.key ?? null,
    announcement,
    listProps: { ref: listRef, onKeyDownCapture, onClickCapture },
    tabProps: (key: string) => ({ "data-nav-key": key, "aria-keyshortcuts": "Alt+ArrowUp Alt+ArrowDown", onPointerDown: press(key) }),
  };
}
