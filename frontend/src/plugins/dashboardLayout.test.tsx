// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { ConnectionState } from "@/lib/api";
import { ServerContext } from "@/lib/serverConnection";
import { dashboardLayoutKey, useDashboardLayout, type CardDefault } from "./dashboardLayout";

vi.mock("@/lib/api", () => ({ connectionApi: {} }));
vi.mock("@/lib/host", () => ({ onEvent: () => () => undefined, capabilities: {} }));

const cards: CardDefault[] = [
  { key: "host", columns: 1 },
  { key: "stack", columns: 1 },
  { key: "containers", columns: 2 },
  { key: "deploy.card", columns: 1 },
];
const keys = (list: { key: string }[]) => list.map((card) => card.key);
const saved = () => JSON.parse(window.localStorage.getItem(dashboardLayoutKey) ?? "null");

beforeEach(() => window.localStorage.clear());
afterEach(() => vi.restoreAllMocks());

it("starts in the default order, each card as wide as it asks", () => {
  const { result } = renderHook(() => useDashboardLayout(cards));
  expect(keys(result.current.arranged)).toEqual(["host", "stack", "containers", "deploy.card"]);
  expect(result.current.arranged.map((card) => card.columns)).toEqual([1, 1, 2, 1]);
  expect(result.current.arranged.some((card) => card.hidden)).toBe(false);
  expect(result.current.custom).toBe(false);
});

it("saves a move, a hidden card and a size, and reads them back", () => {
  const first = renderHook(() => useDashboardLayout(cards));
  act(() => first.result.current.moveTo("deploy.card", 0));
  act(() => first.result.current.setHidden("stack", true));
  act(() => first.result.current.setSize("host", 2));
  first.unmount();
  expect(saved()).toEqual({ order: ["deploy.card", "host", "stack", "containers"], hidden: ["stack"], size: { host: 2 } });

  const { result } = renderHook(() => useDashboardLayout(cards));
  expect(keys(result.current.arranged)).toEqual(["deploy.card", "host", "stack", "containers"]);
  expect(result.current.arranged.find((card) => card.key === "stack")?.hidden).toBe(true);
  expect(result.current.arranged.find((card) => card.key === "host")).toMatchObject({ columns: 2, resized: true });
  expect(result.current.custom).toBe(true);
});

it("shows a hidden card again, and forgets a size that is the card's own", () => {
  const { result } = renderHook(() => useDashboardLayout(cards));
  act(() => result.current.setHidden("host", true));
  act(() => result.current.setHidden("host", false));
  act(() => result.current.setSize("containers", 1));
  expect(saved().size).toEqual({ containers: 1 });
  act(() => result.current.setSize("containers", 2));
  // Nothing differs from the default now, so nothing is kept.
  expect(window.localStorage.getItem(dashboardLayoutKey)).toBeNull();
  expect(result.current.custom).toBe(false);
});

it("puts a card that is new after the one before it, and ignores one that has gone, keeping its place", () => {
  window.localStorage.setItem(dashboardLayoutKey, JSON.stringify({
    order: ["containers", "gone.card", "host", "stack"], hidden: ["gone.card"], size: { "gone.card": 2 },
  }));
  const { result } = renderHook(() => useDashboardLayout(cards));
  // deploy.card is new: it follows containers, its predecessor in the default order.
  expect(keys(result.current.arranged)).toEqual(["containers", "deploy.card", "host", "stack"]);
  act(() => result.current.moveTo("stack", 0));
  expect(saved().order).toEqual(["stack", "containers", "gone.card", "deploy.card", "host"]);
  expect(saved().hidden).toEqual(["gone.card"]);
});

it("resets to the default and forgets the saved layout", () => {
  const { result } = renderHook(() => useDashboardLayout(cards));
  act(() => result.current.moveTo("containers", 0));
  act(() => result.current.setHidden("host", true));
  act(() => result.current.reset());
  expect(keys(result.current.arranged)).toEqual(keys(cards));
  expect(window.localStorage.getItem(dashboardLayoutKey)).toBeNull();
});

it("ignores a saved layout that is not one, and entries of the wrong type", () => {
  window.localStorage.setItem(dashboardLayoutKey, "{not json");
  expect(keys(renderHook(() => useDashboardLayout(cards)).result.current.arranged)).toEqual(keys(cards));
  window.localStorage.setItem(dashboardLayoutKey, JSON.stringify({ order: ["stack", 4, "stack"], hidden: "host", size: { host: 3, stack: 2 } }));
  const { result } = renderHook(() => useDashboardLayout(cards));
  expect(keys(result.current.arranged)).toEqual(keys(cards));
  expect(result.current.arranged.map((card) => card.hidden)).toEqual([false, false, false, false]);
  // A size of 3 is not one; stack's 2 is.
  expect(result.current.arranged.map((card) => card.columns)).toEqual([1, 2, 2, 1]);
});

it("works without storage: the layout lasts for the session", () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("denied"); });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("denied"); });
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("denied"); });
  const { result } = renderHook(() => useDashboardLayout(cards));
  act(() => result.current.setHidden("host", true));
  expect(result.current.arranged[0]).toMatchObject({ key: "host", hidden: true });
  act(() => result.current.reset());
  expect(result.current.arranged[0].hidden).toBe(false);
});

it("keeps a layout for each server", () => {
  const server = (id: string): ConnectionState => ({ target: { id, transport: "ssh", settings: { host: id } }, label: id, local: false, status: "connected" });
  const on = (id: string) => ({ children }: { children: ReactNode }) => <ServerContext.Provider value={server(id)}>{children}</ServerContext.Provider>;
  const a = renderHook(() => useDashboardLayout(cards), { wrapper: on("a") });
  act(() => a.result.current.setHidden("host", true));
  act(() => a.result.current.toggleCompact());
  expect(a.result.current.compact).toBe(true);
  const b = renderHook(() => useDashboardLayout(cards), { wrapper: on("b") });
  expect(b.result.current.compact).toBe(false);
  expect(b.result.current.arranged[0].hidden).toBe(false);
  a.unmount();
  b.unmount();
  const reconnected = renderHook(() => useDashboardLayout(cards), { wrapper: on("a") });
  expect(reconnected.result.current.arranged[0].hidden).toBe(true);
});
