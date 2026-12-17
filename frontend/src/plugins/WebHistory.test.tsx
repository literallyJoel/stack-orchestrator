// @vitest-environment jsdom
// The web plugin's History card and its charts.
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { emit } from "@/test/events";
import { LineChart, niceMax, summarise } from "../../../plugins/web/ui/src/charts.jsx";
import { HistoryCard, markersOf } from "../../../plugins/web/ui/src/History.jsx";

const mocks = vi.hoisted(() => ({ stats: { history: vi.fn() }, activity: { recent: vi.fn() } }));
vi.mock("@/lib/api", () => ({ api: {}, pluginApi: {}, statsApi: mocks.stats, activityApi: mocks.activity }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  kind: "web",
  capabilities: {},
  can: () => true,
}));

const GB = 1024 ** 3;
const end = Math.floor(Date.now() / 1000);
const times = [end - 40, end - 30, end - 20, end - 10, end];

const history = (over = {}) => ({
  stackId: "shop", intervalSeconds: 10, times,
  host: {
    cpuPercent: [10, 20, null, 61, 23],
    memoryUsedBytes: [2 * GB, 2 * GB, 3 * GB, 4 * GB, 3 * GB],
    diskUsedBytes: [50 * GB, 50 * GB, 50 * GB, 51 * GB, 51 * GB],
  },
  hostMemoryTotalBytes: 8 * GB, hostDiskTotalBytes: 100 * GB,
  containers: [
    { service: "api", container: "shop-api-1", cpuPercent: [5, 6, 7, 40, 8], memoryBytes: [GB / 4, GB / 4, GB / 4, GB / 2, GB / 4], networkInBytes: [], networkOutBytes: [], restarts: [0, 0, 0, 0, 0] },
    { service: "db", container: "shop-db-1", cpuPercent: [1, 1, 2, 1, 1], memoryBytes: [GB, GB, GB, GB, GB], networkInBytes: [], networkOutBytes: [], restarts: [0, 0, 0, 0, 0] },
  ],
  ...over,
});

const event = (id: number, kind: string, message: string, secondsAgo: number, over = {}) => ({
  id, kind, message, severity: "info", time: new Date((end - secondsAgo) * 1000).toISOString(), ...over,
});

beforeEach(() => {
  vi.clearAllMocks();
  mocks.activity.recent.mockResolvedValue([]);
});

it("summarises a series: last, min and max, skipping gaps", () => {
  expect(summarise([null, 4, 9, null, 6, null])).toEqual({ last: 6, min: 4, max: 9 });
  expect(summarise([null, null])).toBeNull();
  expect(summarise([])).toBeNull();
  expect(niceMax(73, 10)).toBe(100);
  expect(niceMax(3, 10)).toBe(10);
  expect(niceMax(130, 10)).toBe(200);
  expect(niceMax(230, 10)).toBe(500);
});

it("labels the latest history sample separately from live readings, including for screen readers", () => {
  render(<LineChart title="Host CPU" times={times} values={[10, 20, null, 61, 23]} windowSeconds={3600} yMax={100}
    colour="red" format={(v: number) => `${Math.round(v)}%`} />);
  const chart = screen.getByRole("img", { name: "Host CPU: latest sample 23%, lowest 10%, highest 61%" });
  expect(chart.querySelector("svg")).toBeTruthy();
  expect(screen.getByText("latest sample 23%")).toBeTruthy();
  expect(screen.getByText("Min 10% · max 61%")).toBeTruthy();
  // The gap breaks the line in two instead of joining across it.
  expect(chart.querySelectorAll("path[stroke='red']")).toHaveLength(2);
});

it("says so when a series has no data, and shows the value under the pointer", () => {
  const { unmount } = render(<LineChart title="Disk" times={times} values={[null, null, null, null, null]} yMax={1} colour="red" format={String} />);
  expect(screen.getByRole("img", { name: "Disk: no data yet" })).toBeTruthy();
  unmount();

  render(<LineChart title="CPU" times={times} values={[10, 20, 30, 40, 50]} windowSeconds={40} yMax={100} colour="red" format={(v: number) => `${v}%`} />);
  const chart = screen.getByRole("img", { name: /CPU/ });
  vi.spyOn(chart, "getBoundingClientRect").mockReturnValue({ left: 0, width: 200, top: 0, height: 60, right: 200, bottom: 60, x: 0, y: 0, toJSON: () => ({}) });
  fireEvent.pointerMove(chart, { clientX: 100 });
  // Halfway along the window is the third point.
  expect(screen.getByText(/· 30%$/)).toBeTruthy();
  fireEvent.pointerLeave(chart);
  expect(screen.getByText("latest sample 50%")).toBeTruthy();
});

it("separates missing intervals and labels a stopped container's final reading as historical", () => {
  render(<LineChart title="Worker" times={[end - 300, end - 60, end - 50, end]} values={[20, 40, 50, null]}
    windowSeconds={3600} intervalSeconds={10} yMax={100} colour="red" format={(v: number) => `${v}%`} />);
  const chart = screen.getByRole("img", { name: "Worker: last seen 50%, lowest 20%, highest 50%" });
  expect(chart.querySelectorAll("path[stroke='red']")).toHaveLength(2);
  vi.spyOn(chart, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 600, 64));
  for (const clientX of [20, 570, 600]) {
    fireEvent.pointerMove(chart, { clientX });
    expect(screen.getByText("No sample")).toBeTruthy();
  }
  fireEvent.pointerMove(chart, { clientX: 590 });
  expect(screen.getByText(/· 40%$/)).toBeTruthy();
  fireEvent.pointerLeave(chart);
  expect(screen.getByText("last seen 50%")).toBeTruthy();
});

it("shows the local sample time four minutes from the right edge of a one-hour chart", () => {
  const sample = new Date(2026, 11, 16, 0, 13, 49);
  const seconds = sample.getTime() / 1000;
  vi.useFakeTimers({ toFake: ["Date"], now: sample.getTime() + 240_000 });
  try {
    render(<LineChart title="Host disk" times={[seconds - 20, seconds, seconds + 240]} values={[114.5, 114.6, 114.7]}
      windowSeconds={3600} yMax={224.8} colour="red" format={(v: number) => `${v} GB`} />);
    const chart = screen.getByRole("img", { name: /Host disk/ });
    vi.spyOn(chart, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 600, 64));
    fireEvent.pointerMove(chart, { clientX: 560 });
    const localTime = sample.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    expect(screen.getByText(`${localTime} · 114.6 GB`)).toBeTruthy();
  } finally {
    vi.useRealTimers();
  }
});

it("draws host CPU, memory and disk with their summaries, and each container's CPU and memory", async () => {
  mocks.stats.history.mockResolvedValue(history());
  render(<HistoryCard />);
  expect(await screen.findByRole("img", { name: "Host CPU: latest sample 23%, lowest 10%, highest 61%" })).toBeTruthy();
  expect(screen.getByRole("img", { name: "Host memory: latest sample 3.0 GB, lowest 2.0 GB, highest 4.0 GB" })).toBeTruthy();
  expect(screen.getByRole("img", { name: "Host disk: latest sample 51.0 GB, lowest 50.0 GB, highest 51.0 GB" })).toBeTruthy();
  expect(screen.getByRole("img", { name: "api CPU: latest sample 8%, lowest 5%, highest 40%" })).toBeTruthy();
  expect(screen.getByRole("img", { name: "api memory: latest sample 256.0 MB, lowest 256.0 MB, highest 512.0 MB" })).toBeTruthy();
  expect(screen.getByRole("img", { name: /^db CPU/ })).toBeTruthy();
  expect(mocks.stats.history).toHaveBeenCalledWith("", 3600);
});

it("can expand and collapse the compact container charts without losing the service filter", async () => {
  mocks.stats.history.mockResolvedValue(history());
  render(<HistoryCard />);
  const toggle = await screen.findByRole("button", { name: "Show container charts (2)" });
  expect(toggle.getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(toggle);
  const charts = document.getElementById(toggle.getAttribute("aria-controls")!)!;
  fireEvent.change(within(charts).getByRole("combobox"), { target: { value: "api" } });
  fireEvent.click(screen.getByRole("button", { name: "Hide container charts (2)" }));
  fireEvent.click(toggle);
  expect(toggle.getAttribute("aria-expanded")).toBe("true");
  expect(within(charts).getByRole("img", { name: /^api CPU/ })).toBeTruthy();
  expect(within(charts).queryByRole("img", { name: /^db CPU/ })).toBeNull();
});

it("changes the window", async () => {
  mocks.stats.history.mockResolvedValue(history());
  render(<HistoryCard />);
  await screen.findByRole("img", { name: /Host CPU/ });
  expect(screen.getByRole("button", { name: "Last hour" }).getAttribute("aria-pressed")).toBe("true");
  fireEvent.click(screen.getByRole("button", { name: "Last 24 hours" }));
  expect(mocks.stats.history).toHaveBeenLastCalledWith("", 86_400);
  expect(screen.getByRole("button", { name: "Last 24 hours" }).getAttribute("aria-pressed")).toBe("true");
  fireEvent.click(screen.getByRole("button", { name: "Last 6 hours" }));
  expect(mocks.stats.history).toHaveBeenLastCalledWith("", 21_600);
});

it("shows one container's graphs when it is chosen", async () => {
  mocks.stats.history.mockResolvedValue(history());
  render(<HistoryCard />);
  await screen.findByRole("img", { name: /^db CPU/ });
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "api" } });
  expect(screen.queryByRole("img", { name: /^db CPU/ })).toBeNull();
  expect(screen.getByRole("img", { name: /^api CPU/ })).toBeTruthy();
});

it("offers each service once and distinguishes its successive containers", async () => {
  const [api, db] = history().containers;
  mocks.stats.history.mockResolvedValue(history({ containers: [api, { ...api, container: "shop-api-2" }, db] }));
  render(<HistoryCard />);
  const select = await screen.findByLabelText("Show");
  expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["All services", "api", "db"]);
  fireEvent.change(select, { target: { value: "api" } });
  expect(screen.getByRole("img", { name: /^shop-api-1 CPU/ })).toBeTruthy();
  expect(screen.getByRole("img", { name: /^shop-api-2 CPU/ })).toBeTruthy();
  expect(screen.queryByRole("img", { name: /^db CPU/ })).toBeNull();
});

it("marks deploys, rollbacks and restarts on the timeline, from the activity feed", async () => {
  const items = [
    event(4, "container.restarted", "worker restarted", 12, { service: "worker" }),
    event(3, "rollback.finished", "Rolled back to v1", 20, { status: "succeeded" }),
    event(2, "deploy.finished", "Rolled out v2", 30, { status: "succeeded" }),
    event(1, "deploy.finished", "Rolled out v0", 35, { status: "failed" }),
  ];
  expect(markersOf(items, "shop").map((m) => m.kind)).toEqual(["restart", "rollback", "deploy"]);
  expect(markersOf([event(5, "deploy.finished", "Other", 5, { stack: "blog" })], "shop")).toEqual([]);

  mocks.stats.history.mockResolvedValue(history({ containers: [{ ...history().containers[0], service: "worker", container: "shop-worker-1" }] }));
  mocks.activity.recent.mockResolvedValue(items);
  render(<HistoryCard />);
  await screen.findByRole("img", { name: /Host CPU/ });
  const legend = await screen.findByRole("list", { name: "Marks on the graphs" });
  expect(within(legend).getByText("Deploy")).toBeTruthy();
  expect(within(legend).getByText("Rollback")).toBeTruthy();
  expect(within(legend).getByText("Restart")).toBeTruthy();
  const host = screen.getByRole("img", { name: /Host CPU/ });
  expect(host.querySelectorAll("line title")).toHaveLength(3);

  // A restart of one service is not on another's graphs.
  act(() => emit("activity.item", event(6, "container.restarted", "db restarted", 5, { service: "db" })));
  const worker = screen.getByRole("img", { name: /^worker CPU/ });
  expect(worker.querySelectorAll("line title")).toHaveLength(3);
});

it("says what is missing: no samples yet, no containers, or the server not answering", async () => {
  mocks.stats.history.mockResolvedValue(history({ times: [], host: { cpuPercent: [], memoryUsedBytes: [], diskUsedBytes: [] }, containers: [] }));
  const none = render(<HistoryCard />);
  expect(await screen.findByText(/No samples yet/)).toBeTruthy();
  none.unmount();

  mocks.stats.history.mockResolvedValue(history({ containers: [] }));
  const stopped = render(<HistoryCard />);
  expect(await screen.findByText("No container measurements in the last hour.")).toBeTruthy();
  stopped.unmount();

  vi.useFakeTimers();
  mocks.stats.history.mockReturnValue(new Promise(() => undefined));
  render(<HistoryCard />);
  expect(screen.getByText("Loading…")).toBeTruthy();
  act(() => void vi.advanceTimersByTime(16_000));
  expect(screen.getByRole("alert").textContent).toContain("Can't reach the server");
  vi.useRealTimers();
});
