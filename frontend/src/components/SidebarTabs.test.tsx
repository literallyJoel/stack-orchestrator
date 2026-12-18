// @vitest-environment jsdom
import { useState } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Boxes, Activity, ClipboardCheck, Layers } from "lucide-react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Tabs } from "@/components/ui/tabs";
import { navOrderKey } from "@/lib/navOrder";
import { iconOf } from "@/lib/pluginIcons";
import { SidebarTabList, useSidebarNav, type NavTab } from "./SidebarTabs";
import { NavigationOrder } from "./NavigationOrder";

const core = (key: string, name: string, icon: NavTab["icon"]): NavTab => ({ key, value: key, name, icon, section: key });
const coreTabs = [core("stack", "Stack", Boxes), core("checks", "Checks", ClipboardCheck), core("overlays", "Overlays", Layers), core("jobs", "Jobs", Activity)];
const dashboard: NavTab = { key: "web.nav", value: "page:web.dashboard", name: "Dashboard", icon: iconOf("rocket"), accent: "teal" };
const unknown: NavTab = { key: "odd.nav", value: "page:odd.page", name: "Odd", icon: iconOf("no-such-icon"), accent: "sun" };

function Sidebar({ tabs, pluginUpdates }: { tabs: NavTab[]; pluginUpdates?: number }) {
  const nav = useSidebarNav(tabs);
  const [value, setValue] = useState("stack");
  return (
    <Tabs value={value} onValueChange={setValue}>
      <SidebarTabList nav={nav} running={0} pluginUpdates={pluginUpdates} />
      <p data-testid="selected">{value}</p>
      <NavigationOrder tabs={nav.ordered} onMove={nav.moveTo} onReset={nav.reset} custom={nav.custom} />
    </Tabs>
  );
}

const names = () => screen.getAllByRole("tab").map((t) => t.textContent);
const tab = (name: string) => screen.getByRole("tab", { name });
const saved = () => JSON.parse(window.localStorage.getItem(navOrderKey) ?? "null");

beforeEach(() => {
  window.localStorage.clear();
  // jsdom lays nothing out: stack the tabs in a column in document order, 40px apart.
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const i = this.parentElement ? [...this.parentElement.children].indexOf(this) : 0;
    return { left: 0, right: 100, top: i * 40, bottom: i * 40 + 36, width: 100, height: 36, x: 0, y: i * 40, toJSON: () => ({}) };
  });
});
afterEach(() => vi.restoreAllMocks());

it("draws the app's tabs, then the plugin's, then Settings, with the plugin colours", () => {
  render(<Sidebar tabs={[...coreTabs, dashboard, unknown]} />);
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Dashboard", "Odd", "Settings"]);
  expect(tab("Dashboard").getAttribute("data-accent")).toBe("teal");
  expect(tab("Odd").getAttribute("data-accent")).toBe("sun");
  expect(tab("Stack").getAttribute("data-section")).toBe("stack");
});

it("announces pending plugin updates on Settings and removes the count when current", () => {
  const view = render(<Sidebar tabs={coreTabs} pluginUpdates={2} />);
  expect(tab("Settings 2 plugin updates available").textContent).toBe("Settings2");
  view.rerender(<Sidebar tabs={coreTabs} pluginUpdates={0} />);
  expect(tab("Settings").textContent).toBe("Settings");
});

it("moves a focused tab with Alt and an arrow key, keeps its focus, says so and remembers it", async () => {
  const user = userEvent.setup();
  render(<Sidebar tabs={[...coreTabs, dashboard]} />);
  tab("Checks").focus();
  await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(names()).toEqual(["Checks", "Stack", "Overlays", "Jobs", "Dashboard", "Settings"]);
  expect(document.activeElement).toBe(tab("Checks"));
  expect(screen.getByRole("status").textContent).toBe("Checks moved to position 1 of 5");
  expect(saved().slice(0, 2)).toEqual(["checks", "stack"]);
  await user.keyboard("{Alt>}{ArrowDown}{/Alt}{Alt>}{ArrowRight}{/Alt}");
  expect(names()).toEqual(["Stack", "Overlays", "Checks", "Jobs", "Dashboard", "Settings"]);
  expect(document.activeElement).toBe(tab("Checks"));
  // The tab stayed unselected: moving it is not opening it.
  expect(screen.getByTestId("selected").textContent).toBe("stack");
});

it("moves a plugin's tab among the app's, and says when a tab cannot go further", async () => {
  const user = userEvent.setup();
  render(<Sidebar tabs={[...coreTabs, dashboard]} />);
  tab("Dashboard").focus();
  await user.keyboard("{Alt>}{ArrowDown}{/Alt}");
  expect(screen.getByRole("status").textContent).toBe("Dashboard is already last");
  expect(names().slice(-1)[0]).toBe("Settings");
  for (let i = 0; i < 4; i++) await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(names()).toEqual(["Dashboard", "Stack", "Checks", "Overlays", "Jobs", "Settings"]);
  await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(screen.getByRole("status").textContent).toBe("Dashboard is already first");
});

it("leaves the arrow keys alone without Alt, and Settings where it is", async () => {
  const user = userEvent.setup();
  render(<Sidebar tabs={coreTabs} />);
  tab("Stack").focus();
  await user.keyboard("{ArrowDown}");
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Settings"]);
  expect(saved()).toBeNull();
  expect(tab("Settings").hasAttribute("data-nav-key")).toBe(false);
  tab("Settings").focus();
  await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
  expect(names().slice(-1)[0]).toBe("Settings");
  expect(saved()).toBeNull();
});

it("tells keyboard and screen reader users how to move tabs", () => {
  render(<Sidebar tabs={coreTabs} />);
  const list = screen.getByRole("tablist", { name: "Workspace sections" });
  expect(document.getElementById(list.getAttribute("aria-describedby") ?? "")?.textContent).toMatch(/Alt with an arrow key/);
  expect(tab("Stack").getAttribute("aria-keyshortcuts")).toBe("Alt+ArrowUp Alt+ArrowDown");
});

it("starts from the saved order, putting a new tab after its predecessor and ignoring a removed one", () => {
  window.localStorage.setItem(navOrderKey, JSON.stringify(["jobs", "removed.nav", "stack", "checks", "overlays"]));
  render(<Sidebar tabs={[...coreTabs, dashboard]} />);
  expect(names()).toEqual(["Jobs", "Dashboard", "Stack", "Checks", "Overlays", "Settings"]);
});

it("drags a tab to another's place, making way live, and remembers it", () => {
  render(<Sidebar tabs={coreTabs} />);
  fireEvent.pointerDown(tab("Jobs"), { button: 0, clientX: 50, clientY: 3 * 40 + 10 });
  // Not yet a drag: the pointer has barely moved.
  fireEvent.pointerMove(window, { clientX: 51, clientY: 3 * 40 + 11 });
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Settings"]);
  fireEvent.pointerMove(window, { clientX: 50, clientY: 1 * 40 + 10 });
  expect(names()).toEqual(["Stack", "Jobs", "Checks", "Overlays", "Settings"]);
  expect(tab("Jobs").hasAttribute("data-dragging")).toBe(true);
  expect(screen.getByRole("tablist").hasAttribute("data-reordering")).toBe(true);
  fireEvent.pointerMove(window, { clientX: 50, clientY: 0 * 40 + 10 });
  fireEvent.pointerUp(window);
  expect(names()).toEqual(["Jobs", "Stack", "Checks", "Overlays", "Settings"]);
  expect(saved().slice(0, 2)).toEqual(["jobs", "stack"]);
  expect(screen.getByRole("tablist").hasAttribute("data-reordering")).toBe(false);
  expect(screen.getByRole("status").textContent).toBe("Jobs moved to position 1 of 4");
  // The click that ends a drag does not open the tab.
  fireEvent.click(tab("Jobs"));
  expect(screen.getByTestId("selected").textContent).toBe("stack");
});

it("never drags a tab past Settings, whose place is the end", () => {
  render(<Sidebar tabs={coreTabs} />);
  fireEvent.pointerDown(tab("Stack"), { button: 0, clientX: 50, clientY: 10 });
  fireEvent.pointerMove(window, { clientX: 50, clientY: 3 * 40 + 10 });
  fireEvent.pointerMove(window, { clientX: 50, clientY: 4 * 40 + 10 }); // over Settings
  fireEvent.pointerUp(window);
  expect(names()).toEqual(["Checks", "Overlays", "Jobs", "Stack", "Settings"]);
});

it("puts a dragged tab back when Escape is pressed", () => {
  render(<Sidebar tabs={coreTabs} />);
  fireEvent.pointerDown(tab("Jobs"), { button: 0, clientX: 50, clientY: 3 * 40 + 10 });
  fireEvent.pointerMove(window, { clientX: 50, clientY: 10 });
  expect(names()[0]).toBe("Jobs");
  fireEvent.keyDown(window, { key: "Escape" });
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Settings"]);
  fireEvent.pointerUp(window);
  expect(saved()).toBeNull();
});

it("opens a tab that is only clicked, and leaves touch to scroll the page", () => {
  render(<Sidebar tabs={coreTabs} />);
  fireEvent.pointerDown(tab("Jobs"), { button: 0, clientX: 50, clientY: 3 * 40 + 10 });
  fireEvent.pointerUp(window);
  fireEvent.click(tab("Jobs"));
  expect(screen.getByTestId("selected").textContent).toBe("jobs");

  const touch = new MouseEvent("pointerdown", { bubbles: true, button: 0, clientX: 50, clientY: 3 * 40 + 10 });
  Object.defineProperty(touch, "pointerType", { value: "touch" });
  tab("Checks").dispatchEvent(touch);
  fireEvent.pointerMove(window, { clientX: 50, clientY: 10 });
  fireEvent.pointerUp(window);
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Settings"]);
});

it("reorders from Settings with the move buttons, and resets to the default", async () => {
  const user = userEvent.setup();
  render(<Sidebar tabs={[...coreTabs, dashboard]} />);
  const list = screen.getByRole("list", { name: "Sidebar sections" });
  expect(within(list).getAllByRole("listitem").map((row) => row.textContent))
    .toEqual(["Stack", "Checks", "Overlays", "Jobs", "Dashboard"]);
  expect((screen.getByRole("button", { name: "Move Stack up" }) as HTMLButtonElement).disabled).toBe(true);
  expect((screen.getByRole("button", { name: "Move Dashboard down" }) as HTMLButtonElement).disabled).toBe(true);
  expect((screen.getByRole("button", { name: "Reset to default" }) as HTMLButtonElement).disabled).toBe(true);

  await user.click(screen.getByRole("button", { name: "Move Jobs up" }));
  expect(names()).toEqual(["Stack", "Checks", "Jobs", "Overlays", "Dashboard", "Settings"]);
  // The button that was pressed keeps the focus, on the row's new place.
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Move Jobs up" }));
  await user.click(screen.getByRole("button", { name: "Move Dashboard up" }));
  expect(names()).toEqual(["Stack", "Checks", "Jobs", "Dashboard", "Overlays", "Settings"]);

  await user.click(screen.getByRole("button", { name: "Reset to default" }));
  expect(names()).toEqual(["Stack", "Checks", "Overlays", "Jobs", "Dashboard", "Settings"]);
  expect(saved()).toBeNull();
  expect((screen.getByRole("button", { name: "Reset to default" }) as HTMLButtonElement).disabled).toBe(true);
});
