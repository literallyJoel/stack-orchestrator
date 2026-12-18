import { expect, it } from "vitest";
import { applyOrder, moveKey } from "./order";

const defaults = ["stack", "checks", "overlays", "repos", "jobs", "web.dashboard", "deploy.nav"];

it("keeps the default order when nothing is saved", () => {
  expect(applyOrder(defaults, [])).toEqual(defaults);
});

it("uses the saved order, with a new tab after the one before it by default", () => {
  const saved = ["jobs", "stack", "checks", "web.dashboard", "overlays", "repos"];
  // deploy.nav is new: it follows web.dashboard, its predecessor.
  expect(applyOrder(defaults, saved)).toEqual(["jobs", "stack", "checks", "web.dashboard", "deploy.nav", "overlays", "repos"]);
});

it("puts a new first tab first", () => {
  expect(applyOrder(["new", "a", "b"], ["b", "a"])).toEqual(["new", "b", "a"]);
});

it("ignores saved tabs that are no longer there, but keeps their place in the saved order", () => {
  const saved = ["checks", "gone.tab", "stack"];
  expect(applyOrder(["stack", "checks"], saved)).toEqual(["checks", "stack"]);
  expect(applyOrder(["stack", "gone.tab", "checks"], saved)).toEqual(saved);
});

it("moves a tab, leaving absent ones where they were", () => {
  const saved = ["a", "gone", "b", "c"];
  expect(moveKey(["a", "b", "c"], saved, "c", 0)).toEqual(["c", "gone", "a", "b"]);
  expect(moveKey(["a", "b", "c"], saved, "a", 99)).toEqual(["b", "gone", "c", "a"]);
  expect(moveKey(["a", "b", "c"], saved, "nope", 0)).toEqual(saved);
});
