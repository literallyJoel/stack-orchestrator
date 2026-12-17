// @vitest-environment jsdom
import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { deferred, emit } from "@/test/events";
import { useActivity, useAttention, useDiskUsage, useHealth, useStats, useStatsHistory } from "./index";

const stats = vi.hoisted(() => ({
  history: vi.fn(),
  health: vi.fn(),
  attention: vi.fn(),
  diskUsage: vi.fn(),
  endpoints: vi.fn(),
  running: vi.fn(),
  stacksOverview: vi.fn(),
  snapshot: vi.fn(),
  watch: vi.fn(),
}));
const activity = vi.hoisted(() => ({ recent: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: {}, pluginApi: {}, statsApi: stats, activityApi: activity }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  kind: "web",
  capabilities: {},
}));

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

function Attention() {
  const items = useAttention();
  return <p>{items === undefined ? "loading" : items.map((item) => item.message).join(" | ") || "all clear"}</p>;
}

it("keeps one stats stream alive until the last subscriber leaves", async () => {
  stats.watch.mockResolvedValue(undefined);
  const { promise, resolve } = deferred<unknown>();
  stats.snapshot.mockReturnValue(promise);
  function Stats() {
    return <p>{useStats()?.stackId}</p>;
  }
  const first = render(<Stats />);
  const second = render(<Stats />);
  act(() => emit("stats.sample", { stackId: "current" }));
  await act(async () => { resolve({ stackId: "stale" }); });
  expect(screen.getAllByText("current")).toHaveLength(2);
  first.unmount();
  expect(stats.watch).toHaveBeenCalledTimes(1);
  expect(stats.watch).toHaveBeenLastCalledWith(true);
  act(() => emit("stats.sample", { stackId: "next" }));
  expect(screen.getByText("next")).toBeTruthy();
  second.unmount();
  expect(stats.watch).toHaveBeenLastCalledWith(false);
});

it("does not start a second poll while a reading is in flight", async () => {
  const { promise, resolve } = deferred<unknown[]>();
  stats.attention.mockReturnValueOnce(promise).mockResolvedValue([]);
  render(<Attention />);
  await act(() => vi.advanceTimersByTimeAsync(20_000));
  expect(stats.attention).toHaveBeenCalledTimes(1);
  await act(async () => { resolve([{ message: "Disk full" }]); });
  expect(screen.getByText("Disk full")).toBeTruthy();
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(screen.getByText("all clear")).toBeTruthy();
});

it("fetches the attention list at once and again every 10 seconds, keeping the last value when a fetch fails", async () => {
  stats.attention
    .mockResolvedValueOnce([])
    .mockResolvedValueOnce([{ id: "disk", severity: "warning", kind: "disk", message: "The disk is 91% full.", target: { kind: "host" } }])
    .mockRejectedValue(new Error("offline"));
  render(<Attention />);
  expect(await screen.findByText("all clear")).toBeTruthy();

  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(await screen.findByText("The disk is 91% full.")).toBeTruthy();

  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(stats.attention).toHaveBeenCalledTimes(3);
  expect(screen.getByText("The disk is 91% full.")).toBeTruthy();
});

it("stops fetching when the component unmounts", async () => {
  stats.attention.mockResolvedValue([]);
  const { unmount } = render(<Attention />);
  await screen.findByText("all clear");
  unmount();
  await act(() => vi.advanceTimersByTimeAsync(60_000));
  expect(stats.attention).toHaveBeenCalledTimes(1);
});

it("asks for the window and stack it is given, and again when they change", async () => {
  stats.history.mockResolvedValue({ stackId: "shop", intervalSeconds: 10, times: [1, 2], host: { cpuPercent: [1, null], memoryUsedBytes: [], diskUsedBytes: [] }, containers: [] });
  function History({ window }: { window: number }) {
    const history = useStatsHistory(window, "shop");
    return <p>{history ? `${history.times.length} points` : "loading"}</p>;
  }
  const { rerender } = render(<History window={600} />);
  expect(await screen.findByText("2 points")).toBeTruthy();
  expect(stats.history).toHaveBeenLastCalledWith("shop", 600);
  rerender(<History window={86400} />);
  await waitFor(() => expect(stats.history).toHaveBeenLastCalledWith("shop", 86400));
});

it("tells loading from a disk usage the server has not measured yet", async () => {
  stats.diskUsage.mockResolvedValue(null);
  function Disk() {
    const usage = useDiskUsage();
    return <p>{usage === undefined ? "loading" : usage === null ? "not measured" : "measured"}</p>;
  }
  render(<Disk />);
  expect(screen.getByText("loading")).toBeTruthy();
  expect(await screen.findByText("not measured")).toBeTruthy();
});

it("pauses while hidden and refreshes as soon as the page becomes visible", async () => {
  const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
  try {
    stats.attention.mockResolvedValue([]);
    render(<Attention />);
    await act(() => vi.advanceTimersByTimeAsync(20_000));
    expect(stats.attention).not.toHaveBeenCalled();
    visibility.mockReturnValue("visible");
    await act(async () => { document.dispatchEvent(new Event("visibilitychange")); });
    expect(screen.getByText("all clear")).toBeTruthy();
  } finally {
    visibility.mockRestore();
  }
});

it("hides the previous stack's health until the new one replies", async () => {
  const { promise, resolve } = deferred<unknown[]>();
  stats.health.mockResolvedValueOnce([{ service: "web", health: "unhealthy" }]).mockReturnValueOnce(promise);
  function Health({ stack }: { stack: string }) {
    return <p>{useHealth(stack)?.map((c) => `${c.service} ${c.health}`).join() ?? "loading"}</p>;
  }
  const { rerender } = render(<Health stack="shop" />);
  expect(await screen.findByText("web unhealthy")).toBeTruthy();
  expect(stats.health).toHaveBeenCalledWith("shop");
  rerender(<Health stack="reports" />);
  expect(screen.getByText("loading")).toBeTruthy();
  expect(stats.health).toHaveBeenLastCalledWith("reports");
  await act(async () => { resolve([{ service: "api", health: "healthy" }]); });
  expect(screen.getByText("api healthy")).toBeTruthy();
});

const item = (id: number, message: string) => ({ id, time: "2026-12-09T10:00:00Z", kind: "job.finished", severity: "success", message });

function Activity({ limit }: { limit?: number }) {
  const items = useActivity(limit);
  return <ul>{items?.map((entry) => <li key={entry.id}>{entry.message}</li>)}</ul>;
}

it("lists the activity newest first and adds each activity.item event, once, up to its limit", async () => {
  activity.recent.mockResolvedValue([item(2, "Job two succeeded"), item(1, "Job one succeeded")]);
  render(<Activity limit={3} />);
  expect(await screen.findByText("Job two succeeded")).toBeTruthy();
  expect(activity.recent).toHaveBeenCalledWith(3);

  act(() => emit("activity.item", item(3, "Job three succeeded")));
  act(() => emit("activity.item", item(3, "Job three succeeded")));
  expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Job three succeeded", "Job two succeeded", "Job one succeeded"]);

  act(() => emit("activity.item", item(4, "Job four succeeded")));
  expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Job four succeeded", "Job three succeeded", "Job two succeeded"]);
});

it("keeps an event that arrives before the first list", async () => {
  let resolve: (items: unknown[]) => void = () => {};
  activity.recent.mockReturnValue(new Promise((r) => (resolve = r)));
  render(<Activity />);
  act(() => emit("activity.item", item(5, "Early")));
  await act(async () => resolve([item(5, "Stale"), item(4, "Older")]));
  expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Early", "Older"]);
});

it("replaces an item the server sends again, in its place, rather than adding it", async () => {
  activity.recent.mockResolvedValue([item(3, "Job three succeeded"), item(2, "web restarted"), item(1, "Job one succeeded")]);
  render(<Activity />);
  expect(await screen.findByText("web restarted")).toBeTruthy();
  act(() => emit("activity.item", item(2, "web restarted 4 times")));
  expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Job three succeeded", "web restarted 4 times", "Job one succeeded"]);
});
