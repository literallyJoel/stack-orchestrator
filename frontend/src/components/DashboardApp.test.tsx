// @vitest-environment jsdom
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest";
import type { JobInfo, PluginInfo, PluginPlacement } from "@/lib/api";
import { emit } from "@/test/events";
import Dashboard from "../../../plugins/web/ui/src/Dashboard.jsx";
import DashboardApp from "./DashboardApp";

const server = vi.hoisted(() => ({
  list: vi.fn(),
  jobs: vi.fn(),
  snapshot: vi.fn(),
  watch: vi.fn().mockResolvedValue(undefined),
  other: vi.fn(),
  // What the dashboard's cards read, which the dashboard-only mode allows.
  reads: {
    history: vi.fn(), health: vi.fn(), attention: vi.fn(), diskUsage: vi.fn(), endpoints: vi.fn(), running: vi.fn(), stacksOverview: vi.fn(),
  },
  recent: vi.fn(),
}));
// Every other call of the app is a spy that must stay unused.
vi.mock("@/lib/api", () => ({
  api: new Proxy({ jobs: server.jobs }, { get: (target, name) => (name in target ? (target as never)[name] : server.other) }),
  pluginApi: new Proxy({ list: server.list }, { get: (target, name) => (name in target ? (target as never)[name] : server.other) }),
  statsApi: { snapshot: server.snapshot, watch: server.watch, ...server.reads },
  activityApi: { recent: server.recent },
}));
const mode = vi.hoisted(() => ({ dashboardOnly: true }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  kind: "web",
  can: () => false,
  dashboardOnly: () => mode.dashboardOnly,
  capabilities: {},
}));
const components: Record<string, React.ComponentType<never>> = {
  Dashboard: Dashboard as never,
  Elsewhere: () => <p>Another plugin's page</p>,
  Rollout: () => <p>Rollout card</p>,
  Secret: () => <p>Not a card</p>,
};
vi.mock("@/plugins/loader", () => ({ pluginComponent: (p: { component: string }) => components[p.component] }));

const placement = (p: Partial<PluginPlacement>): PluginPlacement => ({
  id: "dashboard", slot: "page", component: "Dashboard", label: "Dashboard", description: "", order: null,
  display: "", columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "", ...p,
});
const plugin = (id: string, placements: PluginPlacement[]): PluginInfo => ({
  id, name: id, version: "1.0.0", description: "", enabled: true, state: "running", message: "",
  incompatible: [], canRollback: false, placements, tools: [], dependencies: { required: [], optional: [] }, settings: null, features: [],
});

beforeEach(() => {
  const { reads } = server;
  reads.history.mockResolvedValue({ stackId: "shop", intervalSeconds: 10, times: [], host: { cpuPercent: [], memoryUsedBytes: [], diskUsedBytes: [] },
    hostMemoryTotalBytes: 0, hostDiskTotalBytes: 0, containers: [] });
  reads.health.mockResolvedValue([]);
  reads.attention.mockResolvedValue([]);
  reads.diskUsage.mockResolvedValue(null);
  reads.endpoints.mockResolvedValue({ stackId: "shop", probing: false, endpoints: [] });
  reads.running.mockResolvedValue({ stackId: "shop", time: "", run: { kind: "main", overlay: "", returnTo: "" }, services: [] });
  reads.stacksOverview.mockResolvedValue([]);
  server.recent.mockResolvedValue([]);
});

afterEach(() => {
  mode.dashboardOnly = true;
  window.localStorage.clear();
  window.history.replaceState(null, "", "/");
});

beforeAll(() => {
  window.matchMedia = ((query: string) => ({
    matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined,
  })) as never;
});

const jobs: JobInfo[] = [{ id: "1", title: "Pull images", status: "failed", startedAt: "2026-12-09T09:30:00Z", endedAt: "2026-12-09T09:31:00Z" }];
const sample = {
  time: "2026-12-09T10:00:00Z", stackId: "shop", containers: [],
  host: { cpuPercent: 12, memoryUsedBytes: 4, memoryTotalBytes: 8, diskUsedBytes: 50, diskTotalBytes: 100 },
};

it("shows the dashboard and its cards, and no navigation or settings", async () => {
  server.list.mockResolvedValue([
    plugin("web", [
      placement({}),
      placement({ id: "dashboardWeb", slot: "nav.item", component: "", page: "dashboard" }),
    ]),
    plugin("deploy", [placement({ id: "card", slot: "dashboard.card", component: "Rollout" })]),
    plugin("other", [
      placement({ id: "page", slot: "page", component: "Elsewhere" }),
      placement({ id: "secret", slot: "settings.section", component: "Secret" }),
    ]),
  ]);
  server.jobs.mockResolvedValue(jobs);
  server.snapshot.mockResolvedValue(sample);
  render(<DashboardApp />);

  expect(await screen.findByText("Rollout card")).toBeTruthy();
  expect(await screen.findByText("Pull images")).toBeTruthy();
  expect(screen.getByRole("heading", { name: "Dashboard" })).toBeTruthy();
  for (const gone of ["Stack", "Checks", "Overlays", "Repos", "Settings", "Jobs"]) {
    expect(screen.queryByRole("tab", { name: gone })).toBeNull();
  }
  expect(screen.queryByRole("tablist")).toBeNull();
  expect(screen.queryByText("Another plugin's page")).toBeNull();
  expect(screen.queryByText("Not a card")).toBeNull();
  emit("stats.sample", {
    ...sample,
    containers: [{ service: "live-api", container: "shop-live-api-1", cpuPercent: 7, memoryBytes: 1024, memoryLimitBytes: 0, networkInBytes: 0, networkOutBytes: 0, restarts: 0 }],
  });
  await waitFor(() => expect(screen.getByRole("row", { name: /live-api/ })).toBeTruthy());

  // The calls are the ones the web plugin and the server allow, which the new cards read.
  expect(server.other).not.toHaveBeenCalled();
  for (const read of [...Object.values(server.reads), server.recent]) expect(read).toHaveBeenCalled();
  expect(server.list).toHaveBeenCalledOnce();
  expect(server.jobs).toHaveBeenCalledOnce();
});

it("says so when there is no dashboard page", async () => {
  server.list.mockResolvedValue([plugin("deploy", [placement({ id: "card", slot: "dashboard.card", component: "Rollout" })])]);
  server.jobs.mockResolvedValue([]);
  render(<DashboardApp />);
  expect(await screen.findByText("The dashboard is not available.")).toBeTruthy();
});

const everything = () => {
  server.list.mockResolvedValue([
    plugin("web", [placement({})]),
    plugin("deploy", [placement({ id: "card", slot: "dashboard.card", component: "Rollout" })]),
  ]);
  server.jobs.mockResolvedValue(jobs);
  server.snapshot.mockResolvedValue(sample);
};

it("lets the viewer arrange the dashboard, keeping it in the browser and making no call to save it", async () => {
  everything();
  server.other.mockClear();
  const user = userEvent.setup();
  render(<DashboardApp />);
  await screen.findByText("Rollout card");
  await user.click(screen.getByRole("button", { name: "Customise" }));
  await user.click(screen.getByRole("button", { name: "Hide Host" }));
  await user.click(screen.getByRole("button", { name: "Move Recent jobs earlier" }));
  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(screen.queryByRole("meter", { name: "CPU" })).toBeNull();
  expect(JSON.parse(window.localStorage.getItem("orchestrator:dashboard-layout")!).hidden).toEqual(["host"]);
  expect(server.other).not.toHaveBeenCalled();
});

it("opens in display mode for ?display=1, with the dashboard's cards and no header around them", async () => {
  everything();
  window.history.replaceState(null, "", "/?display=1");
  render(<DashboardApp />);
  const display = await screen.findByRole("region", { name: "Dashboard display" });
  expect(await within(display).findByText("Rollout card")).toBeTruthy();
  expect(await within(display).findByText("Pull images")).toBeTruthy();
  expect(within(display).getByRole("heading", { name: "shop" })).toBeTruthy();
  const user = userEvent.setup();
  await user.click(within(display).getByRole("button", { name: "Last 6 hours" }));
  const watches = server.watch.mock.calls.length;
  await user.click(within(display).getByRole("button", { name: "Compact" }));
  expect(within(display).getByRole("button", { name: "Last 6 hours" }).getAttribute("aria-pressed")).toBe("true");
  expect(server.watch.mock.calls).toHaveLength(watches);
  // The dashboard-only mode has nowhere else to go: leaving just shows the dashboard.
  await user.click(within(display).getByRole("button", { name: "Exit display mode" }));
  expect(screen.getByRole("button", { name: "Compact" }).getAttribute("aria-pressed")).toBe("true");
  expect(screen.queryByRole("region", { name: "Dashboard display" })).toBeNull();
  expect(window.location.search).toBe("");
  expect(screen.getByRole("heading", { name: "Dashboard" })).toBeTruthy();
});

it("loads the full app again when a display-mode address, which skipped it, is left", async () => {
  everything();
  mode.dashboardOnly = false;
  const assign = vi.fn();
  vi.stubGlobal("location", { ...window.location, assign, search: "?display=1", href: "http://localhost/dash?display=1&x=1#top" });
  render(<DashboardApp />);
  await userEvent.setup().click(await screen.findByRole("button", { name: "Exit display mode" }));
  expect(assign).toHaveBeenCalledWith("http://localhost/dash?x=1#top");
  vi.unstubAllGlobals();
});
