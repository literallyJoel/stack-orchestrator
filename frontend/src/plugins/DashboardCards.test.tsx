// @vitest-environment jsdom
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { PluginInfo, PluginPlacement } from "@/lib/api";
import { emit } from "@/test/events";
import { DashboardCards, DashboardDisplayContext, displayRequested, type DashboardCard } from "./DashboardCards";
import { dashboardLayoutKey } from "./dashboardLayout";
import { page } from "./dashboardLive";
import { PlacementsContext, placementsOf } from "./placements";

const host = vi.hoisted(() => ({ kind: "web" }));
// The read the dashboard makes to tell a lost connection from a server that cannot measure. It fails,
// as it does once the connection is gone, unless a test says the server answers.
const stats = vi.hoisted(() => ({ diskUsage: () => Promise.reject(new Error("connection closed")) as Promise<unknown> }));
vi.mock("@/lib/api", () => ({ api: {}, pluginApi: {}, connectionApi: {}, statsApi: stats }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  get kind() { return host.kind; },
  capabilities: {},
}));
vi.mock("./loader", () => ({
  pluginComponent: () => ({ stack }: { stack: { id: string } }) => <p>Rollout of {stack.id}</p>,
}));

const placement = (columns: number): PluginPlacement => ({
  id: "card", slot: "dashboard.card", component: "Card", label: "Deployment", description: "", order: null,
  display: "", columns, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "",
});
const deploy = (columns = 1): PluginInfo => ({
  id: "deploy", name: "Deploy", version: "1.0.0", description: "", enabled: true, state: "running", message: "",
  incompatible: [], canRollback: false, placements: [placement(columns)], tools: [], dependencies: { required: [], optional: [] },
  settings: null, features: [],
});

const builtins: DashboardCard[] = [
  { key: "host", title: "Host", children: <p>Host body</p> },
  { key: "stack", title: "Stack", children: <p>Stack body</p> },
  { key: "containers", title: "Containers", columns: 2, children: <p>Containers body</p> },
  { key: "jobs", title: "Recent jobs", children: <p>Recent jobs body</p> },
];
const stack = { id: "shop", name: "Shop Front", active: true };

function draw(options: { cards?: DashboardCard[]; plugins?: PluginInfo[]; stack?: typeof stack | undefined; onExit?: () => void } = {}) {
  const { cards = builtins, plugins = [deploy()], onExit } = options;
  const dashboard = (withStack: typeof stack | undefined) => (
    <DashboardDisplayContext.Provider value={{ onExit }}>
      <PlacementsContext.Provider value={placementsOf(plugins)}>
        <DashboardCards stack={withStack} cards={cards} />
      </PlacementsContext.Provider>
    </DashboardDisplayContext.Provider>
  );
  const view = render(dashboard("stack" in options ? options.stack : stack));
  return { ...view, again: (next: Parameters<typeof dashboard>[0]) => view.rerender(dashboard(next)) };
}

// The cards in the order they are drawn, as their bodies say.
const drawn = () => screen.queryAllByText(/ body$|^Rollout of/).map((node) => node.textContent?.replace(/ body$/, "").replace(/^Rollout of.*/, "Deployment"));
const last = <T,>(list: T[], back = 1) => list[list.length - back];
const frames = () => screen.getAllByRole("group").map((frame) => frame.getAttribute("aria-label"));
const frame = (name: string) => screen.getByRole("group", { name });
const saved = () => JSON.parse(window.localStorage.getItem(dashboardLayoutKey) ?? "null");
const customise = async (user: ReturnType<typeof userEvent.setup>) => user.click(screen.getByRole("button", { name: "Customise" }));

beforeEach(() => {
  // jsdom has no matchMedia; the theme follows the system through it.
  window.matchMedia = ((query: string) => ({
    matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined,
  })) as never;
  window.localStorage.clear();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  host.kind = "web";
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.documentElement.style.fontSize = "";
});

it("draws the page's cards, then the plugins', spanning the columns they ask for", () => {
  draw({ plugins: [deploy(2)] });
  expect(drawn()).toEqual(["Host", "Stack", "Containers", "Recent jobs", "Deployment"]);
  expect(screen.getByText("Containers body").closest('[data-columns="2"]')).toBeTruthy();
  expect(screen.getByText("Host body").closest('[data-columns="2"]')).toBeNull();
  expect(screen.getByText("Rollout of shop").closest('[data-columns="2"]')).toBeTruthy();
});

it("shows a plugin's card waiting until the stack is known, and then the card", () => {
  const view = draw({ stack: undefined });
  expect(screen.getByText("Waiting for the first measurements…")).toBeTruthy();
  expect(screen.queryByText(/Rollout of/)).toBeNull();
  view.again(stack);
  expect(screen.getByText("Rollout of shop")).toBeTruthy();
});

it("contains a card that throws, and says which", () => {
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  const Broken = () => { throw new Error("boom"); };
  draw({ cards: [{ key: "bad", title: "Bad card", children: <Broken /> }, ...builtins] });
  expect(screen.getByRole("alert").textContent).toBe("Bad card: boom");
  expect(screen.getByText("Host body")).toBeTruthy();
});

it("keeps compact spacing through reloads, editing and display mode without changing card choices", async () => {
  const user = userEvent.setup();
  const layout = { order: ["jobs", "host"], hidden: ["stack"], size: { host: 2 } };
  localStorage.setItem(dashboardLayoutKey, JSON.stringify(layout));
  const view = draw();
  const grid = () => document.querySelector("[data-slot=dashboard-grid]")!;
  const toggle = () => screen.getByRole("button", { name: "Compact" });
  expect(toggle().getAttribute("aria-pressed")).toBe("false");
  const original = drawn();
  await user.click(toggle());
  expect(grid().getAttribute("data-density")).toBe("compact");
  expect(saved()).toEqual({ ...layout, compact: true });
  view.unmount();
  draw();
  expect(toggle().getAttribute("aria-pressed")).toBe("true");
  expect(drawn()).toEqual(original);
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  expect(grid().getAttribute("data-density")).toBe("compact");
  await user.click(screen.getByRole("button", { name: "Exit display mode" }));
  await customise(user);
  expect(grid().getAttribute("data-density")).toBe("compact");
  await user.click(screen.getByRole("button", { name: "Reset layout" }));
  expect(grid().getAttribute("data-density")).toBe("standard");
  expect(saved()).toBeNull();
});

it("keeps layout editing controls out of the toolbar until customising", async () => {
  draw();
  expect(screen.getByRole("button", { name: "Display mode" })).toBeTruthy();
  expect(screen.queryByRole("group")).toBeNull();
  expect(screen.queryByRole("button", { name: "Reset layout" })).toBeNull();
  await customise(userEvent.setup());
  expect(frames()).toEqual(["Host", "Stack", "Containers", "Recent jobs", "Deployment"]);
  expect(screen.getByRole("button", { name: "Reset layout" })).toHaveProperty("disabled", true);
  expect(screen.queryByRole("button", { name: "Display mode" })).toBeNull();
  // The cards are drawn but cannot be used while arranging.
  expect(screen.getByText("Host body").closest("[inert]")).toBeTruthy();
  await userEvent.setup().click(screen.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("group")).toBeNull();
});

it("hides and shows a card, remembers it, and says so", async () => {
  const user = userEvent.setup();
  const view = draw();
  await customise(user);
  await user.click(screen.getByRole("button", { name: "Hide Stack" }));
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Stack hidden")).toBe(true);
  // Still there to show again, but with no body.
  expect(frame("Stack").hasAttribute("data-hidden")).toBe(true);
  expect(within(frame("Stack")).queryByText("Stack body")).toBeNull();
  expect(saved().hidden).toEqual(["stack"]);

  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(drawn()).toEqual(["Host", "Containers", "Recent jobs", "Deployment"]);

  // A new visit has it hidden still.
  view.unmount();
  draw();
  expect(drawn()).not.toContain("Stack");
  await customise(user);
  await user.click(screen.getByRole("button", { name: "Show Stack" }));
  expect(saved()).toBeNull();
  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(drawn()).toEqual(["Host", "Stack", "Containers", "Recent jobs", "Deployment"]);
});

it("says when every card is hidden, and offers to customise", async () => {
  const user = userEvent.setup();
  window.localStorage.setItem(dashboardLayoutKey, JSON.stringify({ hidden: ["host", "stack", "containers", "jobs", "deploy.card"] }));
  draw();
  expect(screen.getByText("Every card is hidden.")).toBeTruthy();
  const buttons = screen.getAllByRole("button", { name: "Customise" });
  await user.click(buttons[buttons.length - 1]);
  expect(frames()).toHaveLength(5);
});

it("moves a card with its buttons, which stop at the ends", async () => {
  const user = userEvent.setup();
  draw();
  await customise(user);
  expect(screen.getByRole("button", { name: "Move Host earlier" })).toHaveProperty("disabled", true);
  expect(screen.getByRole("button", { name: "Move Deployment later" })).toHaveProperty("disabled", true);
  await user.click(screen.getByRole("button", { name: "Move Recent jobs earlier" }));
  expect(frames()).toEqual(["Host", "Stack", "Recent jobs", "Containers", "Deployment"]);
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Recent jobs moved to position 3 of 5")).toBe(true);
  expect(saved().order).toEqual(["host", "stack", "jobs", "containers", "deploy.card"]);
});

it("moves a focused card with Alt and an arrow key, keeps its focus and says so", async () => {
  const user = userEvent.setup();
  draw();
  await customise(user);
  frame("Containers").focus();
  await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(frames()).toEqual(["Host", "Containers", "Stack", "Recent jobs", "Deployment"]);
  expect(document.activeElement).toBe(frame("Containers"));
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Containers moved to position 2 of 5")).toBe(true);
  await user.keyboard("{Alt>}{ArrowDown}{/Alt}{Alt>}{ArrowRight}{/Alt}");
  expect(frames()).toEqual(["Host", "Stack", "Recent jobs", "Containers", "Deployment"]);

  // The end of the line is said, not wrapped round.
  for (let i = 0; i < 3; i++) await user.keyboard("{Alt>}{ArrowDown}{/Alt}");
  expect(last(frames())).toBe("Containers");
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Containers is already last")).toBe(true);
  // From a button on the card, too; and the arrow keys alone do not move it.
  await user.click(screen.getByRole("button", { name: "Hide Containers" }));
  await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(last(frames(), 2)).toBe("Containers");
  await user.keyboard("{ArrowUp}");
  expect(last(frames(), 2)).toBe("Containers");
  expect(frame("Containers").getAttribute("aria-keyshortcuts")).toBe("Alt+ArrowUp Alt+ArrowDown");
});

// Frames sit in a column of 50px rows, in the order they are drawn.
function layOutFrames() {
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const all = [...document.querySelectorAll("[data-nav-key]")];
    const i = all.indexOf(this);
    const [top, bottom] = i < 0 ? [0, 0] : [i * 50, i * 50 + 40];
    return { left: 0, right: 100, top, bottom, width: 100, height: bottom - top, x: 0, y: top, toJSON: () => ({}) };
  });
}

it("drags a card with the pointer: the others make way, and it is saved when let go", async () => {
  const user = userEvent.setup();
  draw();
  await customise(user);
  layOutFrames();
  fireEvent.pointerDown(frame("Host"), { button: 0, clientX: 50, clientY: 10 });
  // The pointer has barely moved: not a drag yet.
  fireEvent.pointerMove(window, { clientX: 51, clientY: 11 });
  expect(frames()).toEqual(["Host", "Stack", "Containers", "Recent jobs", "Deployment"]);
  fireEvent.pointerMove(window, { clientX: 50, clientY: 2 * 50 + 10 });
  expect(frames()).toEqual(["Stack", "Containers", "Host", "Recent jobs", "Deployment"]);
  // Not saved until it is dropped.
  expect(saved()).toBeNull();
  fireEvent.pointerUp(window);
  expect(frames()).toEqual(["Stack", "Containers", "Host", "Recent jobs", "Deployment"]);
  expect(saved().order).toEqual(["stack", "containers", "host", "jobs", "deploy.card"]);
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Host moved to position 3 of 5")).toBe(true);
});

it("puts a dragged card back on Escape, and ignores a touch, which scrolls", async () => {
  const user = userEvent.setup();
  draw();
  await customise(user);
  layOutFrames();
  fireEvent.pointerDown(frame("Host"), { button: 0, clientX: 50, clientY: 10 });
  fireEvent.pointerMove(window, { clientX: 50, clientY: 3 * 50 + 10 });
  expect(frames()[3]).toBe("Host");
  fireEvent.keyDown(window, { key: "Escape" });
  fireEvent.pointerUp(window);
  expect(frames()[0]).toBe("Host");
  expect(saved()).toBeNull();

  const touch = new MouseEvent("pointerdown", { bubbles: true, button: 0, clientX: 50, clientY: 10 });
  Object.defineProperty(touch, "pointerType", { value: "touch" });
  frame("Host").dispatchEvent(touch);
  fireEvent.pointerMove(window, { clientX: 50, clientY: 3 * 50 + 10 });
  fireEvent.pointerUp(window);
  expect(frames()[0]).toBe("Host");
});

it("switches between shared and full rows and saves only overrides", async () => {
  const user = userEvent.setup();
  const { unmount } = draw();
  await customise(user);
  const hostSize = screen.getByRole("button", { name: "Host: full width" });
  const containersSize = screen.getByRole("button", { name: "Containers: full width" });
  expect(hostSize.getAttribute("aria-pressed")).toBe("false");
  expect(containersSize.getAttribute("aria-pressed")).toBe("true");
  await user.click(hostSize);
  await user.click(containersSize);
  expect(hostSize.getAttribute("aria-pressed")).toBe("true");
  expect(containersSize.getAttribute("aria-pressed")).toBe("false");
  expect(saved().size).toEqual({ host: 2, containers: 1 });
  await user.click(screen.getByRole("button", { name: "Done" }));
  unmount();
  draw();
  await customise(user);
  expect(screen.getByRole("button", { name: "Host: full width" }).getAttribute("aria-pressed")).toBe("true");
  expect(screen.getByRole("button", { name: "Containers: full width" }).getAttribute("aria-pressed")).toBe("false");
  await user.click(screen.getByRole("button", { name: "Host: full width" }));
  expect(saved().size).toEqual({ containers: 1 });
});

it("resets the layout to the default", async () => {
  const user = userEvent.setup();
  draw();
  await customise(user);
  await user.click(screen.getByRole("button", { name: "Move Host later" }));
  await user.click(screen.getByRole("button", { name: "Hide Recent jobs" }));
  await user.click(screen.getByRole("button", { name: "Host: full width" }));
  expect(screen.getByRole("button", { name: "Reset layout" })).toHaveProperty("disabled", false);
  await user.click(screen.getByRole("button", { name: "Reset layout" }));
  expect(frames()).toEqual(["Host", "Stack", "Containers", "Recent jobs", "Deployment"]);
  expect(screen.getByRole("group", { name: "Recent jobs" }).hasAttribute("data-hidden")).toBe(false);
  expect(window.localStorage.getItem(dashboardLayoutKey)).toBeNull();
  expect(screen.getByRole("button", { name: "Reset layout" })).toHaveProperty("disabled", true);
  expect(screen.getAllByRole("status").some((s) => s.textContent === "Layout reset to the default")).toBe(true);
});

it("puts a new card at its default place and ignores a removed one", () => {
  window.localStorage.setItem(dashboardLayoutKey, JSON.stringify({ order: ["jobs", "removed.card", "host"], hidden: ["removed.card"] }));
  draw();
  // stack follows host, its predecessor, and containers follows stack. The plugin's card follows jobs.
  expect(drawn()).toEqual(["Recent jobs", "Deployment", "Host", "Stack", "Containers"]);
});

it("keeps the saved place of a plugin's card while its plugin is off", async () => {
  const user = userEvent.setup();
  const view = draw();
  await customise(user);
  await user.click(screen.getByRole("button", { name: "Move Deployment earlier" }));
  view.unmount();
  const off = draw({ plugins: [] });
  expect(drawn()).toEqual(["Host", "Stack", "Containers", "Recent jobs"]);
  off.unmount();
  draw();
  expect(drawn()).toEqual(["Host", "Stack", "Containers", "Deployment", "Recent jobs"]);
});

it("works when the browser has no storage", async () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("denied"); });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("denied"); });
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("denied"); });
  const user = userEvent.setup();
  draw();
  await customise(user);
  await user.click(screen.getByRole("button", { name: "Hide Host" }));
  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(drawn()).not.toContain("Host");
});

// Display mode

const display = () => screen.getByRole("region", { name: "Dashboard display" });

it.each(["desktop", "web"])("switches display density in place and remembers it on %s", async (kind) => {
  host.kind = kind;
  const user = userEvent.setup();
  const layout = { hidden: ["stack"], order: ["jobs", "host"], size: { host: 2 } };
  localStorage.setItem(dashboardLayoutKey, JSON.stringify(layout));
  window.history.replaceState(null, "", "/?display=1");
  const view = draw();
  const toggle = () => within(display()).getByRole("button", { name: "Compact" });
  const hostCard = screen.getByText("Host body");
  const grid = hostCard.closest("[data-slot=dashboard-grid]")!;
  const standardScale = document.documentElement.style.fontSize;
  const order = drawn();
  expect(toggle().getAttribute("aria-pressed")).toBe("false");
  expect(grid.classList.contains("dashboard-wall")).toBe(true);
  await user.click(toggle());
  expect(toggle().getAttribute("aria-pressed")).toBe("true");
  expect(document.documentElement.style.fontSize).not.toBe(standardScale);
  expect(grid.classList.contains("dashboard-rows")).toBe(true);
  expect(grid.getAttribute("data-density")).toBe("compact");
  expect(screen.getByText("Host body")).toBe(hostCard);
  expect(drawn()).toEqual(order);
  expect(saved()).toEqual({ ...layout, compact: true });
  expect(window.location.search).toBe("?display=1");
  view.unmount();
  draw();
  expect(toggle().getAttribute("aria-pressed")).toBe("true");
  await user.click(toggle());
  expect(document.documentElement.style.fontSize).toBe(standardScale);
  expect(saved()).toEqual(layout);
  await user.click(toggle());
  await user.keyboard("{Escape}");
  expect(document.documentElement.style.fontSize).toBe("");
  expect(screen.getByRole("button", { name: "Compact" }).getAttribute("aria-pressed")).toBe("true");
});

it("leaves display mode when full screen ends, as Esc does in full screen", async () => {
  const user = userEvent.setup();
  let fullscreen: Element | null = null;
  Object.defineProperty(document, "fullscreenElement", { configurable: true, get: () => fullscreen });
  try {
    draw();
    await user.click(screen.getByRole("button", { name: "Display mode" }));
    fullscreen = document.documentElement;
    act(() => { document.dispatchEvent(new Event("fullscreenchange")); });
    expect(display()).toBeTruthy();
    // The browser takes Esc to leave full screen, and the page only hears the change.
    fullscreen = null;
    act(() => { document.dispatchEvent(new Event("fullscreenchange")); });
    expect(screen.queryByRole("region", { name: "Dashboard display" })).toBeNull();
    expect(window.location.search).toBe("");
  } finally {
    delete (document as { fullscreenElement?: unknown }).fullscreenElement;
  }
});

it("follows Settings' theme on the desktop, with no switch of its own", async () => {
  host.kind = "desktop";
  const user = userEvent.setup();
  draw();
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  expect(display().className.split(" ")).not.toContain("dark");
  expect(within(display()).queryByRole("button", { name: /^Theme:/ })).toBeNull();
});

it("gives a browser a theme switch that steps through system, light and dark", async () => {
  localStorage.removeItem("orchestrator:theme");
  const user = userEvent.setup();
  draw();
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  await user.click(within(display()).getByRole("button", { name: "Theme: System. Switch to Light" }));
  expect(document.documentElement.classList.contains("dark")).toBe(false);
  await user.click(within(display()).getByRole("button", { name: "Theme: Light. Switch to Dark" }));
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  expect(localStorage.getItem("orchestrator:theme")).toBe("dark");
  await user.click(within(display()).getByRole("button", { name: "Theme: Dark. Switch to System" }));
  expect(localStorage.getItem("orchestrator:theme")).toBe("system");
});

it("enters display mode with its button: a header with the stack and a clock, and the cards", async () => {
  const user = userEvent.setup();
  draw();
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  expect(within(display()).getByRole("heading", { name: "Shop Front" })).toBeTruthy();
  expect(within(display()).getByText(/^\d{1,2}[:.]\d{2}/)).toBeTruthy();
  expect(within(display()).getByText("Host body")).toBeTruthy();
  expect(within(display()).getByText("Rollout of shop")).toBeTruthy();
  // In larger type.
  expect(document.documentElement.style.fontSize).toContain("clamp");
  // The address can now be bookmarked.
  expect(window.location.search).toBe("?display=1");
  expect(screen.queryByRole("button", { name: "Customise" })).toBeNull();
});

it("enters display mode from the address, in the viewer's layout without the cards they hid", () => {
  window.history.replaceState(null, "", "/?display=1");
  window.localStorage.setItem(dashboardLayoutKey, JSON.stringify({ hidden: ["stack"], order: ["jobs"] }));
  draw();
  expect(drawn()).toEqual(["Host", "Containers", "Recent jobs", "Deployment"]);
  expect(within(display()).getByText("Recent jobs body")).toBeTruthy();
});

it("reads the address's display parameter", () => {
  expect(displayRequested("?display=1")).toBe(true);
  expect(displayRequested("?x=1&display=true")).toBe(true);
  expect(displayRequested("?display")).toBe(true);
  expect(displayRequested("?display=0")).toBe(false);
  expect(displayRequested("?display=false")).toBe(false);
  expect(displayRequested("")).toBe(false);
});

it("leaves display mode with Escape or the exit button, and the address forgets it", async () => {
  const user = userEvent.setup();
  const onExit = vi.fn();
  draw({ onExit });
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("region", { name: "Dashboard display" })).toBeNull();
  expect(window.location.search).toBe("");
  expect(document.documentElement.style.fontSize).toBe("");
  expect(onExit).toHaveBeenCalledTimes(1);
  expect(screen.getByRole("button", { name: "Customise" })).toBeTruthy();

  await user.click(screen.getByRole("button", { name: "Display mode" }));
  await user.click(screen.getByRole("button", { name: "Exit display mode" }));
  expect(screen.queryByRole("region", { name: "Dashboard display" })).toBeNull();
  expect(onExit).toHaveBeenCalledTimes(2);
});

it("leaves an open dialog's Escape to the dialog", async () => {
  const user = userEvent.setup();
  draw();
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  const dialog = document.createElement("div");
  dialog.setAttribute("role", "dialog");
  document.body.append(dialog);
  await user.keyboard("{Escape}");
  expect(display()).toBeTruthy();
  dialog.remove();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("region", { name: "Dashboard display" })).toBeNull();
});

it("keeps the screen awake while it is on, and carries on when it cannot", async () => {
  const release = vi.fn().mockResolvedValue(undefined);
  const request = vi.fn().mockResolvedValue({ release });
  vi.stubGlobal("navigator", { ...navigator, wakeLock: { request } });
  const user = userEvent.setup();
  draw();
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  await act(async () => undefined);
  expect(request).toHaveBeenCalledWith("screen");
  await user.keyboard("{Escape}");
  expect(release).toHaveBeenCalled();

  request.mockRejectedValue(new Error("battery saver"));
  await user.click(screen.getByRole("button", { name: "Display mode" }));
  await act(async () => undefined);
  expect(display()).toBeTruthy();
});

it("shows the stack's name, and the clock follows the time", () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
  vi.setSystemTime(new Date("2026-12-14T09:05:00"));
  window.history.replaceState(null, "", "/?display=1");
  draw();
  const time = () => within(display()).getByText(/^\d{1,2}[:.]\d{2}/).textContent;
  const before = time();
  act(() => { vi.setSystemTime(new Date("2026-12-14T09:07:00")); vi.advanceTimersByTime(1_000); });
  expect(time()).not.toBe(before);
});

// Staying live

const sample = { time: "2026-12-14T10:00:00Z", stackId: "shop" };

it("says it is reconnecting when samples stop, and is fine again when they resume", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
  window.history.replaceState(null, "", "/?display=1");
  draw();
  act(() => { emit("stats.sample", sample); vi.advanceTimersByTime(10_000); });
  expect(screen.queryByText("Reconnecting…")).toBeNull();
  await act(async () => { vi.advanceTimersByTime(30_000); });
  expect(within(display()).getByText("Reconnecting…")).toBeTruthy();
  act(() => emit("stats.sample", sample));
  expect(screen.queryByText("Reconnecting…")).toBeNull();
});

it("loads the page again by itself once the server answers, but not in a loop", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
  const reload = vi.spyOn(page, "reload").mockImplementation(() => undefined);
  const answer = vi.fn().mockRejectedValue(new TypeError("Failed to fetch"));
  vi.stubGlobal("fetch", answer);
  window.history.replaceState(null, "", "/?display=1");
  draw();
  await act(async () => { vi.advanceTimersByTime(22_000); });
  expect(screen.getByText("Reconnecting…")).toBeTruthy();
  // The server is still down: it keeps asking.
  await act(async () => { vi.advanceTimersByTime(10_000); });
  expect(answer).toHaveBeenCalled();
  expect(reload).not.toHaveBeenCalled();
  // And now it is back.
  answer.mockResolvedValue({ status: 200, ok: true });
  await act(async () => { vi.advanceTimersByTime(5_000); });
  expect(reload).toHaveBeenCalledTimes(1);
  // A reload that did not bring samples is not repeated at once.
  await act(async () => { vi.advanceTimersByTime(20_000); });
  expect(reload).toHaveBeenCalledTimes(1);
  await act(async () => { vi.advanceTimersByTime(30_000); });
  expect(reload).toHaveBeenCalledTimes(2);
});

it("is not reconnecting, and does not reload, while the server answers but sends no samples", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "setTimeout", "clearTimeout", "Date"] });
  const reload = vi.spyOn(page, "reload").mockImplementation(() => undefined);
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ status: 200, ok: true }));
  // Docker is down, say: the server is there, but has nothing to sample.
  const answered = vi.spyOn(stats, "diskUsage").mockResolvedValue(null);
  window.history.replaceState(null, "", "/?display=1");
  draw();
  await act(async () => { vi.advanceTimersByTime(90_000); });
  expect(answered).toHaveBeenCalled();
  expect(screen.queryByText("Reconnecting…")).toBeNull();
  expect(reload).not.toHaveBeenCalled();

  // Then the connection goes too.
  answered.mockRejectedValue(new Error("connection closed"));
  await act(async () => { vi.advanceTimersByTime(10_000); });
  expect(within(display()).getByText("Reconnecting…")).toBeTruthy();
});

it("does not ask the server in the desktop app, and not outside display mode", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
  const reload = vi.spyOn(page, "reload").mockImplementation(() => undefined);
  const answer = vi.fn().mockResolvedValue({ status: 200, ok: true });
  vi.stubGlobal("fetch", answer);

  const normal = draw();
  await act(async () => { vi.advanceTimersByTime(60_000); });
  // A notice in the page, and no reload under someone who is using it.
  expect(screen.getByText("Updates have stopped, so what is shown may be out of date.")).toBeTruthy();
  normal.unmount();

  host.kind = "desktop";
  window.history.replaceState(null, "", "/?display=1");
  draw();
  await act(async () => { vi.advanceTimersByTime(60_000); });
  expect(screen.getByText("Reconnecting…")).toBeTruthy();
  expect(answer).not.toHaveBeenCalled();
  expect(reload).not.toHaveBeenCalled();
});
