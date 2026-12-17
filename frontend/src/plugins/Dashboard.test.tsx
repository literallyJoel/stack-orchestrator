// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { JobInfo, PluginInfo } from "@/lib/api";
import { JobsContext } from "@/lib/inlineJob";
import { PlacementsContext, placementsOf } from "@/plugins/placements";
import { emit } from "@/test/events";
import Dashboard from "../../../plugins/web/ui/src/Dashboard.jsx";

const stats = vi.hoisted(() => ({
  snapshot: vi.fn(), watch: vi.fn().mockResolvedValue(undefined), history: vi.fn(), health: vi.fn(), attention: vi.fn(),
  diskUsage: vi.fn(), endpoints: vi.fn(), running: vi.fn(), stacksOverview: vi.fn(),
}));
const activity = vi.hoisted(() => ({ recent: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: {}, pluginApi: { call: vi.fn().mockRejectedValue(new Error("off")) }, statsApi: stats, activityApi: activity }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  kind: "web",
  capabilities: {},
  can: () => true,
}));
// Stands in for the chunk another plugin's card would be imported from.
vi.mock("@/plugins/loader", () => ({
  pluginComponent: () => ({ stack }: { stack: { id: string } }) => <p>Rollout of {stack.id}</p>,
}));

const sample = (cpu: number, restarts: number) => ({
  time: "2026-12-09T10:00:00Z",
  stackId: "shop",
  containers: [{
    service: "api", container: "shop-api-1", cpuPercent: cpu, memoryBytes: 256 * 1024 ** 2,
    memoryLimitBytes: 0, networkInBytes: 0, networkOutBytes: 0, restarts,
  }],
  host: {
    cpuPercent: 12, memoryUsedBytes: 4 * 1024 ** 3, memoryTotalBytes: 8 * 1024 ** 3,
    diskUsedBytes: 50 * 1024 ** 3, diskTotalBytes: 100 * 1024 ** 3,
  },
});

const jobs: JobInfo[] = [
  { id: "1", title: "Start stack", status: "succeeded", startedAt: "2026-12-09T09:00:00Z", endedAt: "2026-12-09T09:01:00Z" },
  { id: "2", title: "Pull images", status: "failed", startedAt: "2026-12-09T09:30:00Z", endedAt: "2026-12-09T09:31:00Z" },
];

const card = (columns: number) => ({
  id: "rollout", slot: "dashboard.card", component: "Rollout", label: "Rollout", description: "", order: null,
  display: "", columns, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "",
});
const deploy = (columns: number): PluginInfo => ({
  id: "deploy", name: "Deploy", version: "1.0.0", description: "", enabled: true, state: "running", message: "",
  incompatible: [], canRollback: false, placements: [card(columns)], tools: [], dependencies: { required: [], optional: [] },
  settings: null, features: [],
});

const history = { stackId: "shop", intervalSeconds: 10, times: [], host: { cpuPercent: [], memoryUsedBytes: [], diskUsedBytes: [] },
  hostMemoryTotalBytes: 0, hostDiskTotalBytes: 0, containers: [] };
const healthy = (restarts: number) => [{
  service: "api", container: "shop-api-1", state: "running", health: "healthy", startedAt: "2026-12-09T08:00:00Z", exitCode: 0, oomKilled: false, restarts,
}];

// What the server answers for each card besides the stats sample.
function serverAnswers() {
  stats.history.mockResolvedValue(history);
  stats.health.mockResolvedValue(healthy(0));
  stats.attention.mockResolvedValue([]);
  stats.diskUsage.mockResolvedValue(null);
  stats.endpoints.mockResolvedValue({ stackId: "shop", probing: false, endpoints: [] });
  stats.running.mockResolvedValue({ stackId: "shop", time: "", run: { kind: "main", overlay: "", returnTo: "" }, services: [] });
  stats.stacksOverview.mockResolvedValue([{ id: "shop", name: "Shop", active: true, containers: 1, running: 1, total: 1, unhealthy: 0 }]);
  activity.recent.mockResolvedValue([]);
}

function drawDashboard(plugins: PluginInfo[] = []) {
  serverAnswers();
  stats.snapshot.mockResolvedValue(sample(40, 0));
  return render(
    <JobsContext.Provider value={jobs}>
      <PlacementsContext.Provider value={placementsOf(plugins)}>
        <Dashboard />
      </PlacementsContext.Provider>
    </JobsContext.Provider>,
  );
}

const cardOf = (title: string) => screen.getByText(title, { selector: "[data-slot=card-title]" }).closest("[data-slot=card]") as HTMLElement;

it("shows the host, the services and recent jobs, newest job first", async () => {
  drawDashboard();
  expect(await screen.findByRole("meter", { name: "Memory" })).toHaveProperty("ariaValueNow", "50");
  expect(screen.getByRole("meter", { name: "Disk" })).toHaveProperty("ariaValueNow", "50");
  const row = await screen.findByRole("row", { name: /api/ });
  expect(within(row).getByText("40%")).toBeTruthy();
  expect(within(row).getByText("256.0 MB")).toBeTruthy();
  expect(within(row).getByText("healthy")).toBeTruthy();
  const titles = within(cardOf("Recent jobs")).getAllByRole("listitem").map((item) => item.textContent);
  expect(titles).toEqual(["Pull imagesfailed", "Start stacksucceeded"]);
});

it("has every card a monitor needs, in the default order, the wide ones across both columns", async () => {
  drawDashboard();
  await screen.findByRole("row", { name: /api/ });
  const cards = [...document.querySelectorAll("[data-slot=dashboard-grid] > div")];
  const titles = cards.map((cell) => cell.querySelector("[data-slot=card-title]")?.textContent ?? "Needs attention");
  expect(titles).toEqual([
    "Needs attention", "Host", "All stacks", "Services", "History", "What's running", "Endpoints", "Docker disk use", "Recent jobs", "Activity",
  ]);
  const wide = cards.filter((cell) => cell.classList.contains("lg:col-span-2")).map((cell) => titles[cards.indexOf(cell)]);
  expect(wide).toEqual(["Needs attention", "Services", "History", "Activity"]);
  // Nothing wrong, so the attention strip is one quiet line in its place.
  expect(await screen.findByText(/All good/)).toBeTruthy();
});

it("shares one stack overview between the active stack and the list", async () => {
  stats.stacksOverview.mockClear();
  drawDashboard();
  expect(await within(cardOf("All stacks")).findByText("Shop")).toBeTruthy();
  expect(stats.stacksOverview).toHaveBeenCalledTimes(1);
});

it("updates when a stats.sample event arrives", async () => {
  drawDashboard();
  const row = await screen.findByRole("row", { name: /api/ });
  expect(within(row).getByText("40%")).toBeTruthy();
  act(() => emit("stats.sample", sample(75, 3)));
  const updated = screen.getByRole("row", { name: /api/ });
  expect(within(updated).getByText("75%")).toBeTruthy();
});

it("watches stats while the dashboard is open and stops when it closes", async () => {
  const { unmount } = drawDashboard();
  await screen.findByRole("meter", { name: "CPU" });
  expect(stats.watch).toHaveBeenLastCalledWith(true);
  unmount();
  expect(stats.watch).toHaveBeenLastCalledWith(false);
  // Nothing listens for samples once it has closed.
  expect(() => emit("stats.sample", sample(1, 1))).not.toThrow();
});

it("draws another plugin's card with the stack, spanning the columns it asks for", async () => {
  drawDashboard([deploy(2)]);
  const rollout = await screen.findByText("Rollout of shop");
  expect(rollout.closest("[data-plugin]")?.getAttribute("data-plugin")).toBe("deploy");
  expect(rollout.closest(".lg\\:col-span-2")).toBeTruthy();
});

it("gives a card one column by default", async () => {
  drawDashboard([deploy(0)]);
  const rollout = await screen.findByText("Rollout of shop");
  expect(rollout.closest(".lg\\:col-span-2")).toBeNull();
});

it("says in each card that its data is awaited, and offers the layout controls meanwhile", async () => {
  serverAnswers();
  stats.health.mockReturnValue(new Promise(() => undefined));
  stats.snapshot.mockReturnValue(new Promise(() => undefined));
  render(
    <JobsContext.Provider value={jobs}>
      <PlacementsContext.Provider value={placementsOf([deploy(1)])}>
        <Dashboard />
      </PlacementsContext.Provider>
    </JobsContext.Provider>,
  );
  // The host and the services, and the plugin's card, which has no stack to show yet.
  expect(screen.getAllByText("Waiting for the first measurements…")).toHaveLength(3);
  expect(screen.getByText("Pull images")).toBeTruthy();
  expect(screen.queryByText(/Rollout of/)).toBeNull();
  expect(screen.getByRole("button", { name: "Customise" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Display mode" })).toBeTruthy();
});

it("keeps the viewer's order of the built-in cards and the plugin's", async () => {
  window.localStorage.setItem("orchestrator:dashboard-layout", JSON.stringify({ order: ["deploy.rollout", "jobs", "services", "host"] }));
  drawDashboard([deploy(1)]);
  await screen.findByText("Rollout of shop");
  const titles = screen.getAllByText(/^(Host|Services|Recent jobs)$/, { selector: "[data-slot=card-title]" }).map((t) => t.textContent);
  expect(titles).toEqual(["Recent jobs", "Services", "Host"]);
  expect(screen.getByText("Rollout of shop").compareDocumentPosition(screen.getByText("Recent jobs")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  window.localStorage.clear();
});
