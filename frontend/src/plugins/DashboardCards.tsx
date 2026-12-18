import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ArrowLeft, ArrowRight, Columns2, Eye, EyeOff, Layers, ListCollapse, Monitor, Moon, RotateCcw, SlidersHorizontal, Sun, X } from "lucide-react";
import type { StackItem } from "@/sdk";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { kind } from "@/lib/host";
import { useTheme, type ThemePreference } from "@/lib/theme";
import { cn } from "@/lib/utils";
import { useTabReorder } from "@/lib/useTabReorder";
import { Placement, PluginScope } from "./Slot";
import { placementKey, usePlacements } from "./placements";
import { useDashboardLayout, type ArrangedCard } from "./dashboardLayout";
import { useRecover, useStale, useWakeLock } from "./dashboardLive";
import "./dashboard.css";

/**
 * A card a dashboard page draws itself, beside the plugins' dashboard.card
 * placements. `key` names it for the viewer's layout and stays the same
 * across versions; `columns` is how wide it starts (1 by default).
 */
export type DashboardCard = { key: string; title: string; columns?: 1 | 2; children: ReactNode };

/** What the dashboard's hosts decide about display mode. */
export const DashboardDisplayContext = createContext<{
  /** Called after display mode has ended, for a host that entered it by its address and has nowhere else to be. */
  onExit?: () => void;
}>({});

const displayParam = "display";

/** Whether the page's address asks for display mode: `?display=1`. */
export function displayRequested(search: string = window.location.search): boolean {
  const value = new URLSearchParams(search).get(displayParam);
  return value !== null && value !== "0" && value !== "false";
}

/** The current address with display mode on or off, for a bookmark or a reload to keep it. */
function withDisplay(on: boolean): URL {
  const url = new URL(window.location.href);
  if (on) url.searchParams.set(displayParam, "1");
  else url.searchParams.delete(displayParam);
  return url;
}

function rememberDisplay(on: boolean) {
  try {
    window.history.replaceState(window.history.state, "", withDisplay(on));
  } catch {
    // An address that cannot change: the mode lasts until it is left.
  }
}

/** The address without display mode, for a host that leaves it by loading the page again. */
export const leaveDisplayAddress = () => withDisplay(false).href;

/** The browser's full screen, which an address cannot ask for: only a click can. Failures are fine. */
function setFullscreen(on: boolean) {
  try {
    if (on && !document.fullscreenElement) void document.documentElement.requestFullscreen?.().catch(() => undefined);
    if (!on && document.fullscreenElement) void document.exitFullscreen?.().catch(() => undefined);
  } catch {
    // No full screen here, such as a webview that does not offer it.
  }
}

type Entry = { key: string; title: string; columns: 1 | 2; render: () => ReactNode };

/**
 * The dashboard's cards in the viewer's layout: the page's own `cards`, then
 * the dashboard.card placements of the plugins. A card of 2 columns spans
 * the grid except on a standard wall display. `stack` is the active
 * stack, undefined while loading, or null when no stack is selected.
 *
 * It also draws the controls that belong to the dashboard: Customise (show,
 * hide, move and resize the cards, or reset them) and Display mode (the cards
 * alone, full screen, for a monitor across the room).
 */
export function DashboardCards({ stack, cards = [] }: { stack?: StackItem | null; cards?: DashboardCard[] }) {
  const placements = usePlacements("dashboard.card");
  const entries: Entry[] = [
    ...cards.map((card): Entry => ({
      key: card.key,
      title: card.title,
      columns: card.columns === 2 ? 2 : 1,
      render: () => <PluginScope label={card.title}>{card.children}</PluginScope>,
    })),
    ...(stack === null ? [] : placements).map((p): Entry => ({
      key: placementKey(p),
      title: p.label || p.id,
      columns: p.columns === 2 ? 2 : 1,
      render: () => stack
        ? <Placement placement={p} props={{ stack }} />
        : <WaitingCard title={p.label || p.id} />,
    })),
  ];
  const byKey = new Map(entries.map((entry) => [entry.key, entry]));
  const layout = useDashboardLayout(entries.map(({ key, columns }) => ({ key, columns })));
  const titleOf = (key: string) => byKey.get(key)?.title ?? key;

  const reorder = useTabReorder({ keys: layout.arranged.map((card) => card.key), onMove: layout.moveTo, labelOf: titleOf });
  const [editing, setEditing] = useState(false);
  const [display, setDisplay] = useState(() => displayRequested());
  const [notice, setNotice] = useState("");
  const { onExit } = useContext(DashboardDisplayContext);
  const stale = useStale();
  const hint = useId();

  const enterDisplay = () => {
    setEditing(false);
    setDisplay(true);
    rememberDisplay(true);
    setFullscreen(true);
  };
  const exitDisplay = () => {
    setDisplay(false);
    rememberDisplay(false);
    setFullscreen(false);
    onExit?.();
  };

  // While a card is dragged, the others already make way for it.
  const arranged = reorder.shown.flatMap((key) => layout.arranged.find((card) => card.key === key) ?? []);
  const visible = arranged.filter((card) => !card.hidden);

  if (display) {
    return (
      <DisplayMode stack={stack} stale={stale} layout={layout} onExit={exitDisplay}>
        <Grid display compact={layout.compact}>
          {visible.map((card) => (
            <Cell key={card.key} columns={card.columns}>{byKey.get(card.key)!.render()}</Cell>
          ))}
        </Grid>
        {visible.length === 0 && <Empty hiddenAll={arranged.length > 0} />}
      </DisplayMode>
    );
  }

  const say = (message: string) => setNotice(message);
  return (
    <>
      {arranged.length > 0 && (
        <div className="col-span-full mb-3 flex flex-wrap items-center justify-end gap-2" data-slot="dashboard-toolbar">
          {editing ? (
            <>
              <p id={hint} className="mr-auto min-w-0 text-xs text-muted-foreground">
                Drag a card, or press Alt with an arrow key, to move it. The buttons on each card hide, resize or move it.
              </p>
              <Button variant="outline" disabled={!layout.custom} onClick={() => { layout.reset(); say("Layout reset to the default"); }}>
                <RotateCcw aria-hidden="true" /> Reset layout
              </Button>
              <Button onClick={() => { setEditing(false); say("Finished customising"); }}>Done</Button>
            </>
          ) : (
            <>
              {stack === null && <h2 className="flex-1 text-sm font-medium">No active stack</h2>}
              {stack && (
                <h2 className="flex min-w-0 flex-1 items-center gap-2 text-sm font-bold">
                  <Layers aria-hidden="true" className="size-4 shrink-0" />
                  <span className="sr-only">Active stack</span>
                  <span className="truncate" title={stack.name || stack.id}>{stack.name || stack.id}</span>
                </h2>
              )}
              <CompactToggle layout={layout} />
              <Button variant="outline" title="Customise" onClick={() => { setEditing(true); say("Customising the dashboard"); }}>
                <SlidersHorizontal aria-hidden="true" /> <span className="max-sm:sr-only">Customise</span>
              </Button>
              <Button variant="outline" title="Display mode" onClick={enterDisplay}>
                <Monitor aria-hidden="true" /> <span className="max-sm:sr-only">Display mode</span>
              </Button>
            </>
          )}
        </div>
      )}
      {stale && <StaleNotice />}
      <Grid compact={layout.compact} reordering={reorder.dragging !== null} editing={editing} describedBy={editing ? hint : undefined} {...(editing ? reorder.listProps : {})}>
        {(editing ? arranged : visible).map((card, index) => {
          const entry = byKey.get(card.key)!;
          if (!editing) return <Cell key={card.key} columns={card.columns}>{entry.render()}</Cell>;
          return (
            <Frame
              key={card.key}
              card={card}
              title={entry.title}
              first={index === 0}
              last={index === arranged.length - 1}
              dragging={reorder.dragging === card.key}
              dragProps={reorder.tabProps(card.key)}
              onMove={(step) => {
                layout.moveTo(card.key, index + step);
                say(`${entry.title} moved to position ${index + step + 1} of ${arranged.length}`);
              }}
              onHidden={(hidden) => {
                layout.setHidden(card.key, hidden);
                say(`${entry.title} ${hidden ? "hidden" : "shown"}`);
              }}
              onSize={(size) => {
                layout.setSize(card.key, size);
                say(`${entry.title} ${size === 2 ? "takes a full row" : "shares a row"}`);
              }}
            >
              {entry.render()}
            </Frame>
          );
        })}
      </Grid>
      {!editing && visible.length === 0 && (
        <Empty hiddenAll={arranged.length > 0} onCustomise={() => setEditing(true)} />
      )}
      <p role="status" aria-live="polite" className="sr-only">{notice}</p>
      <p role="status" aria-live="polite" className="sr-only">{reorder.announcement}</p>
    </>
  );
}

type Density = Pick<ReturnType<typeof useDashboardLayout>, "compact" | "toggleCompact">;

function CompactToggle({ layout, display }: { layout: Density; display?: boolean }) {
  return (
    <Button variant={layout.compact ? "secondary" : "outline"} aria-pressed={layout.compact} onClick={layout.toggleCompact}
      size={display ? "lg" : "default"} className={display ? "max-sm:w-8 max-sm:px-0" : undefined} title="Compact">
      <ListCollapse aria-hidden="true" /> <span className={display ? "max-sm:sr-only" : undefined}>Compact</span>
    </Button>
  );
}

function Grid({ compact, display, editing, reordering, describedBy, children, ...rest }: {
  compact: boolean;
  display?: boolean;
  editing?: boolean;
  reordering?: boolean;
  describedBy?: string;
  children: ReactNode;
} & React.HTMLAttributes<HTMLDivElement> & { ref?: React.Ref<HTMLDivElement> }) {
  return (
    <div
      {...rest}
      data-slot="dashboard-grid"
      data-density={compact ? "compact" : "standard"}
      data-reordering={reordering ? "" : undefined}
      aria-describedby={describedBy}
      className={cn(
        "dashboard-grid",
        compact ? "gap-3" : "gap-4",
        display && !compact ? "dashboard-wall" : "dashboard-rows flex flex-wrap",
        editing && "select-none",
      )}
    >
      {children}
    </div>
  );
}

/** A card's place in the grid. It spans two columns where the grid has them. */
function Cell({ columns, children }: { columns: 1 | 2; children: ReactNode }) {
  return <div data-columns={columns} className="dashboard-cell min-w-0">{children}</div>;
}

/**
 * A card while the viewer customises: its content as it looks but inert, under
 * a bar to move, resize or hide it. A hidden card shows only its bar.
 */
function Frame({ card, title, first, last, dragging, dragProps, onMove, onHidden, onSize, children }: {
  card: ArrangedCard;
  title: string;
  first: boolean;
  last: boolean;
  dragging: boolean;
  dragProps: object;
  onMove: (step: -1 | 1) => void;
  onHidden: (hidden: boolean) => void;
  onSize: (size: 1 | 2) => void;
  children: ReactNode;
}) {
  const wide = card.columns === 2;
  return (
    <section
      role="group"
      aria-label={title}
      tabIndex={0}
      data-dragging={dragging ? "" : undefined}
      data-hidden={card.hidden ? "" : undefined}
      data-columns={card.columns}
      className={cn(
        "dashboard-frame min-w-0 cursor-grab rounded-lg border-2 border-dashed border-outline bg-muted/30 p-1.5 outline-none",
        "focus-visible:ring-2 focus-visible:ring-ring/50",
      )}
      {...dragProps}
    >
      <div className="flex items-center gap-1 pb-1.5">
        <span className="dashboard-frame-grip" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate px-1 text-xs font-semibold">
          {title}{card.hidden && <span className="font-normal text-muted-foreground"> (hidden)</span>}
        </span>
        <Button variant="ghost" size="icon-sm" disabled={first} aria-label={`Move ${title} earlier`} title="Move earlier" onClick={() => onMove(-1)}>
          <ArrowLeft aria-hidden="true" />
        </Button>
        <Button variant="ghost" size="icon-sm" disabled={last} aria-label={`Move ${title} later`} title="Move later" onClick={() => onMove(1)}>
          <ArrowRight aria-hidden="true" />
        </Button>
        <Button variant={wide ? "secondary" : "ghost"} size="icon-sm" aria-pressed={wide} aria-label={`${title}: full width`}
          title="Full width" onClick={() => onSize(wide ? 1 : 2)}>
          <Columns2 aria-hidden="true" />
        </Button>
        <Button variant="ghost" size="icon-sm" aria-label={`${card.hidden ? "Show" : "Hide"} ${title}`} title={card.hidden ? "Show" : "Hide"}
          onClick={() => onHidden(!card.hidden)}>
          {card.hidden ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
        </Button>
      </div>
      {!card.hidden && (
        <div inert className="pointer-events-none select-none">{children}</div>
      )}
    </section>
  );
}

function Empty({ hiddenAll, onCustomise }: { hiddenAll: boolean; onCustomise?: () => void }) {
  return (
    <div className="grid justify-items-center gap-2 rounded-lg border border-dashed border-outline p-8 text-center text-sm text-muted-foreground">
      <p>{hiddenAll ? "Every card is hidden." : "There is nothing to show yet."}</p>
      {hiddenAll && onCustomise && <Button variant="outline" onClick={onCustomise}>Customise</Button>}
    </div>
  );
}

function WaitingCard({ title }: { title: string }) {
  return (
    <Card size="sm">
      <CardHeader><CardTitle>{title}</CardTitle></CardHeader>
      <CardContent><p className="text-muted-foreground">Waiting for the first measurements…</p></CardContent>
    </Card>
  );
}

function StaleNotice() {
  return (
    <p role="status" className="col-span-full mb-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
      Updates have stopped, so what is shown may be out of date.
    </p>
  );
}

const themeCycle: { value: ThemePreference; label: string; icon: typeof Sun }[] = [
  { value: "system", label: "System", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
];

/** Steps through the themes, for a browser, which has no Settings to choose one in. */
function ThemeSwitch() {
  const { preference, selectTheme } = useTheme();
  const at = Math.max(0, themeCycle.findIndex((t) => t.value === preference));
  const { label, icon: Icon } = themeCycle[at];
  const next = themeCycle[(at + 1) % themeCycle.length];
  return (
    <Button variant="outline" size="icon-lg" aria-label={`Theme: ${label}. Switch to ${next.label}`} title={`Theme: ${label}`}
      onClick={() => selectTheme(next.value)}>
      <Icon aria-hidden="true" />
    </Button>
  );
}

/**
 * Display mode: a window-sized view with a slim header, for a spare monitor or
 * a TV, in the theme the user chose. A browser has no Settings to choose one
 * in, so its header has a theme switch; the desktop app's follows Settings. Esc or the exit button leaves it. It keeps the
 * screen awake, uses larger type, and when the server stops sending samples
 * says it is reconnecting and recovers by itself.
 */
function DisplayMode({ stack, stale, layout, onExit, children }: {
  stack?: StackItem | null; stale: boolean; layout: Density; onExit: () => void; children: ReactNode;
}) {
  useWakeLock(true);
  useRecover(stale, true);

  useLayoutEffect(() => {
    const root = document.documentElement;
    const { fontSize } = root.style;
    const { overflow } = document.body.style;
    // The card breakpoints also use rem. Keep room for four compact cards on a laptop.
    root.style.fontSize = layout.compact ? "clamp(16px, 1vw, 28px)" : "clamp(18px, 0.7vw + 11px, 34px)";
    document.body.style.overflow = "hidden";
    return () => {
      root.style.fontSize = fontSize;
      document.body.style.overflow = overflow;
    };
  }, [layout.compact]);

  // In full screen the browser keeps Esc to leave full screen, and the page never
  // hears it: leaving full screen, however it happens, leaves display mode too.
  const wasFullscreen = useRef(false);
  useEffect(() => {
    const onChange = () => {
      if (document.fullscreenElement) wasFullscreen.current = true;
      else if (wasFullscreen.current) onExit();
    };
    document.addEventListener("fullscreenchange", onChange);
    document.addEventListener("webkitfullscreenchange", onChange);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      document.removeEventListener("webkitfullscreenchange", onChange);
    };
  }, [onExit]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      // Esc belongs to an open dialog first.
      if (event.key !== "Escape" || event.defaultPrevented || document.querySelector('[role="dialog"]')) return;
      onExit();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onExit]);

  return (
    <div role="region" aria-label="Dashboard display" data-slot="dashboard-display"
      className="dashboard-display fixed inset-0 z-40 flex flex-col bg-background text-foreground">
      <header className="flex flex-none flex-wrap items-center gap-2 border-b border-foreground/40 px-2 py-2 sm:gap-3 sm:px-4">
        <Layers aria-hidden="true" className="size-6 flex-none max-sm:hidden" />
        <h1 className="min-w-0 flex-1 truncate text-xl font-bold">{stack === null ? "No active stack" : stack?.name || stack?.id || "Dashboard"}</h1>
        {stale && (
          <p role="status" className="flex-none rounded-md border border-destructive bg-destructive/15 px-2 py-0.5 text-sm font-semibold text-destructive max-sm:order-last max-sm:basis-full">
            Reconnecting…
          </p>
        )}
        <Clock />
        <CompactToggle layout={layout} display />
        {kind === "web" && <ThemeSwitch />}
        <Button variant="outline" size="icon-lg" aria-label="Exit display mode" title="Exit display mode (Esc)" onClick={onExit}>
          <X aria-hidden="true" />
        </Button>
      </header>
      <main className={cn("min-h-0 flex-1 overflow-y-auto", layout.compact ? "p-3" : "p-4")}>{children}</main>
    </div>
  );
}

const timeFormat = () => new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
const dateFormat = () => new Date().toLocaleDateString([], { weekday: "short", day: "numeric", month: "short" });

function Clock() {
  const [time, setTime] = useState(timeFormat);
  const [date, setDate] = useState(dateFormat);
  useEffect(() => {
    const timer = setInterval(() => {
      setTime(timeFormat());
      setDate(dateFormat());
    }, 1_000);
    return () => clearInterval(timer);
  }, []);
  return (
    <div className="flex-none text-right leading-tight">
      <div className="text-xl font-bold tabular-nums">{time}</div>
      <div className="text-xs text-muted-foreground">{date}</div>
    </div>
  );
}
