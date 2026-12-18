// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import App from "./App";

const mode = vi.hoisted(() => ({ dashboardOnly: false, kind: "web" }));
vi.mock("@/lib/host", () => ({
  accessProblem: () => undefined,
  dashboardOnly: () => mode.dashboardOnly,
  get kind() { return mode.kind; },
  can: () => true,
  onEvent: () => () => undefined,
  capabilities: {},
}));
vi.mock("@/components/DashboardApp", () => ({ default: () => <p>Dashboard shell</p> }));
// The full app is not drawn here, so nothing it would call is answered.
vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>();
  const never = new Proxy({}, { get: () => () => new Promise(() => undefined) });
  return Object.fromEntries(Object.keys(actual).map((name) => [name, /Api$|^api$/.test(name) ? never : actual[name]]));
});

beforeAll(() => {
  window.matchMedia = ((query: string) => ({
    matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined,
  })) as never;
});

afterEach(() => {
  window.history.replaceState(null, "", "/");
  mode.dashboardOnly = false;
  mode.kind = "web";
});

it("gives a browser the dashboard alone for a display-mode address", () => {
  window.history.replaceState(null, "", "/?display=1");
  render(<App />);
  expect(screen.getByText("Dashboard shell")).toBeTruthy();
});

it("gives it the dashboard alone when the web plugin serves only that", () => {
  mode.dashboardOnly = true;
  render(<App />);
  expect(screen.getByText("Dashboard shell")).toBeTruthy();
});

it("does not do so in the desktop app, whose address is its own", () => {
  mode.kind = "desktop";
  window.history.replaceState(null, "", "/?display=1");
  render(<App />);
  expect(screen.queryByText("Dashboard shell")).toBeNull();
});
