// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { navOrderKey, useNavOrder } from "./navOrder";

const defaults = ["stack", "checks", "overlays", "repos", "jobs", "web.dashboard", "deploy.nav"];

beforeEach(() => window.localStorage.clear());
afterEach(() => vi.restoreAllMocks());

it("saves a move and reads it back after a reload", () => {
  const { result, unmount } = renderHook(() => useNavOrder(defaults));
  expect(result.current.custom).toBe(false);
  act(() => result.current.moveTo("jobs", 0));
  expect(result.current.order.slice(0, 2)).toEqual(["jobs", "stack"]);
  expect(result.current.custom).toBe(true);
  unmount();
  expect(renderHook(() => useNavOrder(defaults)).result.current.order[0]).toBe("jobs");
});

it("resets to the default order and forgets what was saved", () => {
  const { result } = renderHook(() => useNavOrder(defaults));
  act(() => result.current.moveTo("jobs", 0));
  act(() => result.current.reset());
  expect(result.current.order).toEqual(defaults);
  expect(result.current.custom).toBe(false);
  expect(window.localStorage.getItem(navOrderKey)).toBeNull();
});

it("follows tabs that come and go", () => {
  window.localStorage.setItem(navOrderKey, JSON.stringify(["deploy.nav", "stack"]));
  const { result, rerender } = renderHook(({ keys }) => useNavOrder(keys), { initialProps: { keys: defaults } });
  expect(result.current.order[0]).toBe("deploy.nav");
  rerender({ keys: defaults.filter((k) => k !== "deploy.nav") });
  expect(result.current.order).toEqual(defaults.filter((k) => k !== "deploy.nav"));
  rerender({ keys: defaults });
  expect(result.current.order[0]).toBe("deploy.nav");
});

it("ignores a saved order that is not a list of names", () => {
  for (const bad of ["{", "null", '{"a":1}', "42"]) {
    window.localStorage.setItem(navOrderKey, bad);
    expect(renderHook(() => useNavOrder(defaults)).result.current.order).toEqual(defaults);
  }
  window.localStorage.setItem(navOrderKey, JSON.stringify(["jobs", 3, null, "jobs", "stack"]));
  const order = renderHook(() => useNavOrder(defaults)).result.current.order;
  expect(order.filter((k) => k === "jobs" || k === "stack")).toEqual(["jobs", "stack"]);
  expect([...order].sort()).toEqual([...defaults].sort());
});

it("still works for the session when storage is unavailable", () => {
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("blocked"); });
  const { result } = renderHook(() => useNavOrder(defaults));
  expect(result.current.order).toEqual(defaults);
  act(() => result.current.moveTo("jobs", 0));
  expect(result.current.order[0]).toBe("jobs");
});
