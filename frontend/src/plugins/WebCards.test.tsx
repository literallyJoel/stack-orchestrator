// @vitest-environment jsdom
// The web plugin's dashboard cards (plugins/web/ui/src), against the real SDK
// hooks and Bandstand with the server's calls mocked.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { PluginsContext } from "@/plugins/placements";
import type { JobInfo, PluginInfo } from "@/lib/api";
import { JobsContext } from "@/lib/inlineJob";
import { PluginDialogs } from "@/plugins/dialogs";
import { handleNavigation } from "@/plugins/navigation";
import { emit } from "@/test/events";
import { AttentionCard, bySeverity } from "../../../plugins/web/ui/src/Attention.jsx";
import { DiskCard } from "../../../plugins/web/ui/src/Disk.jsx";
import { EndpointsCard, certState } from "../../../plugins/web/ui/src/Endpoints.jsx";
import { RunningCard, sameCommit } from "../../../plugins/web/ui/src/Running.jsx";
import { ServicesCard, inRestartLoop, useServiceRows } from "../../../plugins/web/ui/src/Services.jsx";
import { StacksCard } from "../../../plugins/web/ui/src/Stacks.jsx";
import { TimelineCard } from "../../../plugins/web/ui/src/Timeline.jsx";

const mocks = vi.hoisted(() => ({
  stats: {
    health: vi.fn(), diskUsage: vi.fn(), pruneDocker: vi.fn(), endpoints: vi.fn(), running: vi.fn(),
  },
  activity: { recent: vi.fn() },
  plugin: { call: vi.fn() },
  allowed: { deploy: true, prune: true, editStack: true },
}));
vi.mock("@/lib/api", () => ({ api: {}, statsApi: mocks.stats, activityApi: mocks.activity, pluginApi: mocks.plugin }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  kind: "web",
  capabilities: {},
  can: (method: string) => ({
    "deploy.Status": mocks.allowed.deploy,
    "StatsService.PruneDocker": mocks.allowed.prune,
    "SettingsService.SaveStack": mocks.allowed.editStack,
  })[method] ?? true,
}));

const minutes = (n: number) => new Date(Date.now() - n * 60_000).toISOString();
const inDays = (n: number) => new Date(Date.now() + n * 86_400_000 + 3_600_000).toISOString();

beforeEach(() => {
  vi.clearAllMocks();
  mocks.allowed.deploy = true;
  mocks.allowed.prune = true;
  mocks.allowed.editStack = true;
});
afterEach(() => {
  vi.useRealTimers();
});

// ---- Needs attention ----

const item = (id: string, severity: string, message: string, target: { kind: string; id?: string } = { kind: "service", id: "api" }) =>
  ({ id, severity, kind: "unhealthy", message, target });

it("orders attention items by severity and names the severity beside the icon's colour", async () => {
  const items = [
    item("a", "info", "Info one."),
    item("b", "warning", "Warning one."),
    item("c", "critical", "Critical one."),
    item("d", "warning", "Warning two."),
  ];
  render(<AttentionCard items={items} />);
  await screen.findByText("Critical one.");
  const rows = screen.getAllByRole("listitem");
  expect(rows.map((row) => row.getAttribute("data-severity"))).toEqual(["critical", "warning", "warning", "info"]);
  expect(rows.map((row) => row.textContent)).toEqual([
    "Critical: Critical one.", "Warning: Warning one.", "Warning: Warning two.", "Info: Info one.",
  ]);
  expect(screen.getByText("Needs attention (4)")).toBeTruthy();
  expect(bySeverity([item("a", "warning", "w"), item("b", "critical", "c")]).map((i) => i.id)).toEqual(["b", "a"]);
});

it("is one quiet line when all is well, and says it is checking before then", async () => {
  const { rerender } = render(<AttentionCard items={undefined} />);
  expect(screen.getByText("Checking what needs attention…")).toBeTruthy();
  rerender(<AttentionCard items={[]} />);
  expect((await screen.findByText(/All good/)).closest("[role=status]")).toBeTruthy();
  expect(screen.queryByRole("list")).toBeNull();
});

it("says the server is not answering when nothing has arrived after a while", () => {
  vi.useFakeTimers();
  render(<AttentionCard items={undefined} />);
  expect(screen.queryByRole("alert")).toBeNull();
  act(() => void vi.advanceTimersByTime(16_000));
  expect(screen.getByRole("alert").textContent).toContain("Can't reach the server");
});

it("links a target to its screen only where the app has screens", async () => {
  const items = [
    item("a", "critical", "api is unhealthy."),
    item("b", "warning", "Job failed.", { kind: "job", id: "j1" }),
    item("c", "warning", "Disk is nearly full.", { kind: "host" }),
  ];
  const { unmount } = render(<AttentionCard items={items} />);
  await screen.findByText("api is unhealthy.");
  // Dashboard-only: nothing registered, so there is nothing to follow.
  expect(screen.queryByRole("button")).toBeNull();
  unmount();

  const open = vi.fn();
  const stop = handleNavigation(open);
  render(<AttentionCard items={items} />);
  await screen.findByText("api is unhealthy.");
  // A host problem has no screen of its own.
  expect(screen.getAllByRole("button")).toHaveLength(2);
  fireEvent.click(screen.getByRole("button", { name: "Open job" }));
  expect(open).toHaveBeenCalledWith({ page: "jobs", params: { job: "j1" } });
  fireEvent.click(screen.getByRole("button", { name: "Open stack" }));
  expect(open).toHaveBeenLastCalledWith({ page: "stack", params: undefined });
  stop();
});

it("leads from the space Docker can free to cleaning it up, for whoever may", async () => {
  const items = [{ ...item("d", "warning", "Docker can free 25 GB by removing what is unused.", { kind: "docker" }), kind: "docker-space" }];
  mocks.stats.diskUsage.mockResolvedValue(usage);
  mocks.allowed.prune = false;
  const { unmount } = render(<AttentionCard items={items} />);
  await screen.findByText(/Docker can free/);
  expect(screen.queryByRole("button")).toBeNull();
  unmount();

  mocks.allowed.prune = true;
  render(<><AttentionCard items={items} /><PluginDialogs /></>);
  fireEvent.click(await screen.findByRole("button", { name: "Clean up…" }));
  const dialog = await screen.findByRole("dialog", { name: "Clean up Docker" });
  fireEvent.click(await within(dialog).findByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(mocks.stats.pruneDocker).not.toHaveBeenCalled();
});

// ---- Services ----

const container = (over = {}) => ({
  service: "api", container: "shop-api-1", cpuPercent: 40, memoryBytes: 256 * 1024 ** 2, memoryLimitBytes: 0,
  networkInBytes: 1024 ** 2, networkOutBytes: 2048, restarts: 0, ...over,
});
const health = (over = {}) => ({
  service: "api", container: "shop-api-1", state: "running", health: "healthy", startedAt: minutes(125),
  exitCode: 0, oomKilled: false, restarts: 0, ...over,
});

function LiveServices({ containers }: { containers?: ReturnType<typeof container>[] }) {
  return <ServicesCard rows={useServiceRows(containers, undefined)} />;
}

it("merges each container's health with what it uses", async () => {
  mocks.stats.health.mockResolvedValue([
    health(),
    health({
      service: "worker", container: "shop-worker-1", state: "exited", health: "none", startedAt: minutes(300), finishedAt: minutes(10),
      exitCode: 137, oomKilled: true, restarts: 2, lastRestartAt: minutes(200),
    }),
  ]);
  render(<LiveServices containers={[container()]} />);
  const api = await screen.findByRole("row", { name: /api/ });
  expect(within(api).getByText("running")).toBeTruthy();
  expect(within(api).getByText("healthy")).toBeTruthy();
  expect(within(api).getByText("2h 5m")).toBeTruthy();
  expect(within(api).getByText("40%")).toBeTruthy();
  expect(within(api).getByText("256.0 MB")).toBeTruthy();
  expect(within(api).getByText(/↓1\.0 MB ↑2\.0 KB/)).toBeTruthy();

  const worker = screen.getByRole("row", { name: /worker/ });
  expect(within(worker).getByText("exited")).toBeTruthy();
  expect(within(worker).getByText("out of memory")).toBeTruthy();
  expect(within(worker).getByText("exit 137")).toBeTruthy();
  expect(within(worker).getByText("stopped 10 min ago")).toBeTruthy();
  expect(within(worker).getByText(/200 min ago|3 h ago/)).toBeTruthy();
  // No stats for a container that is not running.
  expect(within(worker).getAllByText("–").length).toBeGreaterThan(0);
  expect(screen.getByText("1 of 2 containers running")).toBeTruthy();
});

it("highlights a container that is restarting in a loop, as the server's rule does", async () => {
  const now = Date.now();
  expect(inRestartLoop(health({ state: "restarting" }), now)).toBe(true);
  expect(inRestartLoop(health({ restarts: 3, startedAt: minutes(2) }), now)).toBe(true);
  expect(inRestartLoop(health({ restarts: 3, startedAt: minutes(30) }), now)).toBe(false);
  expect(inRestartLoop(health({ restarts: 2, startedAt: minutes(2) }), now)).toBe(false);

  mocks.stats.health.mockResolvedValue([
    health({ restarts: 5, startedAt: minutes(1), lastRestartAt: minutes(1), health: "unhealthy" }),
    health({ service: "db", container: "shop-db-1" }),
  ]);
  render(<LiveServices containers={[]} />);
  const api = await screen.findByRole("row", { name: /api/ });
  expect(api.hasAttribute("data-looping")).toBe(true);
  expect(within(api).getByText("restart loop")).toBeTruthy();
  expect(within(api).getByText("unhealthy")).toBeTruthy();
  expect(screen.getByRole("row", { name: /db/ }).hasAttribute("data-looping")).toBe(false);
  expect(screen.getByText(/1 unhealthy · 1 restarting in a loop/)).toBeTruthy();
});

it("shows what is running from the stats stream before health arrives, and explains an empty stack", async () => {
  mocks.stats.health.mockReturnValue(new Promise(() => undefined));
  const { unmount } = render(<LiveServices containers={[container()]} />);
  expect(screen.getByRole("row", { name: /api/ })).toBeTruthy();
  unmount();

  mocks.stats.health.mockReturnValue(new Promise(() => undefined));
  const waiting = render(<LiveServices containers={undefined} />);
  expect(screen.getByText("Waiting for the first measurements…")).toBeTruthy();
  waiting.unmount();

  mocks.stats.health.mockResolvedValue([]);
  render(<LiveServices containers={[]} />);
  expect(await screen.findByText(/No containers yet/)).toBeTruthy();
});

// ---- What's running ----

const running = (over = {}) => ({
  stackId: "shop", time: minutes(0), run: { kind: "main", overlay: "", returnTo: "" },
  services: [{
    service: "api", image: "shop-api",
    repos: [{ repo: "api", overlay: "", branch: "main", commit: "abc1234", subject: "Fix the cart", ahead: 2, behind: 1, changed: 3 }],
  }],
  ...over,
});
const deployPlugin: PluginInfo = {
  id: "deploy", name: "Deploy", version: "0.1.0", description: "", enabled: true, state: "running", message: "",
  incompatible: [], canRollback: false, tools: [], dependencies: { required: [], optional: [] }, settings: null, features: [], placements: [],
};

function runningCard(plugins: PluginInfo[] = [deployPlugin]) {
  return <PluginsContext.Provider value={plugins}><RunningCard /></PluginsContext.Provider>;
}

it("only polls for the deployed revision while Deploy is running", async () => {
  mocks.stats.running.mockResolvedValue(running());
  mocks.plugin.call.mockResolvedValue(deployed("abc1234def5678"));
  const view = render(runningCard([]));
  await screen.findByText("Fix the cart");
  expect(mocks.plugin.call).not.toHaveBeenCalled();

  view.rerender(runningCard());
  await screen.findByText("Deployed");
  view.rerender(runningCard([{ ...deployPlugin, enabled: false, state: "stopped" }]));
  expect(screen.queryByText("Deployed")).toBeNull();
  fireEvent(document, new Event("visibilitychange"));
  expect(mocks.plugin.call).toHaveBeenCalledTimes(1);
});

const deployed = (commit: string) => ({ current: { ref: "v1.2", commits: { api: commit }, status: "succeeded" }, running: null });

it("shows the run, and each repo's branch, commit, subject, divergence and local changes", async () => {
  mocks.stats.running.mockResolvedValue(running());
  mocks.plugin.call.mockRejectedValue(new Error("no such method"));
  render(runningCard());
  const repo = await screen.findByText("Fix the cart");
  expect(screen.getByText("Main")).toBeTruthy();
  const row = repo.closest("[data-repo]") as HTMLElement;
  expect(within(row).getByText("main")).toBeTruthy();
  expect(within(row).getByText("abc1234")).toBeTruthy();
  expect(within(row).getByText(/↑2/).textContent).toContain("ahead");
  expect(within(row).getByText(/↓1/).textContent).toContain("behind");
  expect(within(row).getByText("3 uncommitted")).toBeTruthy();
  // The deploy plugin is not answering: no comparison, and no complaint.
  expect(within(row).queryByText(/Deployed|Differs/)).toBeNull();
});

it("compares the checked-out commit with the deployed one", async () => {
  expect(sameCommit("abc1234", "abc1234def5678")).toBe(true);
  expect(sameCommit("abc1234def", "abc1234")).toBe(true);
  expect(sameCommit("abc1234", "fff0000")).toBe(false);
  expect(sameCommit("", "fff0000")).toBe(false);

  mocks.stats.running.mockResolvedValue(running());
  mocks.plugin.call.mockResolvedValue(deployed("abc1234def5678"));
  const match = render(runningCard());
  expect(await screen.findByText("Deployed")).toBeTruthy();
  expect(mocks.plugin.call).toHaveBeenCalledWith("deploy.Status", ["shop"]);
  match.unmount();

  mocks.plugin.call.mockResolvedValue(deployed("9999999fffffff"));
  render(runningCard());
  expect(await screen.findByText("Differs from deployed")).toBeTruthy();
  expect(screen.getByText("9999999")).toBeTruthy();
});

it("refreshes both revisions on job completion without waiting for the next poll", async () => {
  const card = (jobs: JobInfo[]) => <JobsContext.Provider value={jobs}>{runningCard()}</JobsContext.Provider>;
  const job = { id: "1", title: "Deploy", startedAt: minutes(1), endedAt: minutes(0) };
  mocks.stats.running.mockResolvedValue(running());
  mocks.plugin.call.mockResolvedValue(deployed("abc1234def5678"));
  const view = render(card([{ ...job, status: "running" }]));
  await screen.findByText("Deployed");

  const next = running();
  next.services[0].repos[0].commit = "fedcba9";
  mocks.stats.running.mockResolvedValue(next);
  mocks.plugin.call.mockResolvedValue(deployed("9999999fffffff"));
  view.rerender(card([{ ...job, status: "succeeded" }]));
  await screen.findByText("fedcba9");
  await screen.findByText("9999999");
  expect(screen.getByText("Differs from deployed")).toBeTruthy();
});

it("makes no call to the deploy plugin where the role may not, and says when nothing is deployed", async () => {
  mocks.allowed.deploy = false;
  mocks.stats.running.mockResolvedValue(running());
  const blocked = render(runningCard());
  await screen.findByText("Fix the cart");
  expect(mocks.plugin.call).not.toHaveBeenCalled();
  blocked.unmount();

  mocks.allowed.deploy = true;
  mocks.plugin.call.mockResolvedValue({ current: null, running: null });
  render(runningCard());
  expect(await screen.findByText("Nothing has been deployed yet.")).toBeTruthy();
});

it("badges an overlay run and a temporary overlay, and says where the temporary one goes back to", async () => {
  mocks.plugin.call.mockRejectedValue(new Error("off"));
  mocks.stats.running.mockResolvedValue(running({ run: { kind: "overlay", overlay: "feature-x", returnTo: "" } }));
  const overlay = render(runningCard());
  expect(await screen.findByText("Overlay: feature-x")).toBeTruthy();
  overlay.unmount();

  mocks.stats.running.mockResolvedValue(running({
    run: { kind: "temporary", overlay: "try-it", returnTo: "feature-x" },
    services: [{ service: "cache", image: "redis:7", repos: [] }],
  }));
  render(runningCard());
  expect(await screen.findByText("Temporary overlay: try-it")).toBeTruthy();
  expect(screen.getByText("goes back to overlay feature-x")).toBeTruthy();
  expect(screen.getByText("Image only")).toBeTruthy();
});

// ---- Endpoints ----

const endpoint = (over = {}) => ({
  id: "port:web:80", name: "web", service: "web", source: "port", url: "http://localhost:8080", checked: true, up: true,
  statusCode: 200, latencyMs: 42, consecutiveFailures: 0, uptimePercent: 99.84, checks: 500,
  recent: Array.from({ length: 30 }, (_, i) => ({ time: 1000 + i, up: i !== 5, latencyMs: 40 })), ...over,
});

it("shows each endpoint's state, answer, latency, uptime and recent checks", async () => {
  mocks.stats.endpoints.mockResolvedValue({
    stackId: "shop", probing: true,
    endpoints: [
      endpoint(),
      endpoint({
        id: "config:https://api.example.com", name: "api", url: "https://api.example.com", up: false, statusCode: 0, error: "timed out",
        consecutiveFailures: 4, uptimePercent: 80, since: minutes(7), recent: [],
      }),
    ],
  });
  render(<EndpointsCard />);
  const web = (await screen.findByText("http://localhost:8080")).closest("li") as HTMLElement;
  expect(within(web).getByText("Up")).toBeTruthy();
  expect(within(web).getByText("HTTP 200")).toBeTruthy();
  expect(within(web).getByText("42 ms")).toBeTruthy();
  expect(within(web).getByText("99.8% up")).toBeTruthy();
  expect(within(web).getByRole("img", { name: "Last 30 checks: 29 up, 1 down" })).toBeTruthy();

  const api = screen.getByText("https://api.example.com").closest("li") as HTMLElement;
  expect(within(api).getByText("Down")).toBeTruthy();
  expect(within(api).getByText("No answer")).toBeTruthy();
  expect(within(api).getByText(/Timed out · 4 checks in a row · since 7 min ago/)).toBeTruthy();
});

it("warns when a certificate has less than 14 days left", async () => {
  expect(certState(inDays(9))).toEqual({ tone: "warning", text: "Certificate expires in 9 days" });
  expect(certState(inDays(13))?.tone).toBe("warning");
  expect(certState(inDays(14))).toEqual({ tone: undefined, text: "Certificate valid for 14 days" });
  expect(certState(inDays(-3))).toEqual({ tone: "destructive", text: "Certificate expired" });
  expect(certState(undefined as unknown as string)).toBeUndefined();

  mocks.stats.endpoints.mockResolvedValue({
    stackId: "shop", probing: true,
    endpoints: [
      endpoint({ id: "a", name: "soon", url: "https://soon.example.com", certExpiresAt: inDays(9) }),
      endpoint({ id: "b", name: "fine", url: "https://fine.example.com", certExpiresAt: inDays(60) }),
    ],
  });
  render(<EndpointsCard />);
  const soon = (await screen.findByText("https://soon.example.com")).closest("li") as HTMLElement;
  expect(within(soon).getByText("Certificate expires in 9 days").closest("[data-slot=status-badge]")).toBeTruthy();
  const fine = screen.getByText("https://fine.example.com").closest("li") as HTMLElement;
  expect(within(fine).getByText("Certificate valid for 60 days").closest("[data-slot=status-badge]")).toBeNull();
});

it("omits the settings instructions when a dashboard viewer cannot edit the stack", async () => {
  mocks.allowed.editStack = false;
  mocks.stats.endpoints.mockResolvedValue({ stackId: "shop", probing: false, endpoints: [] });
  render(<EndpointsCard />);
  expect((await screen.findByText(/No endpoints found/)).textContent).not.toContain("settings");
});

it("says it is not probing while the stack is stopped, and how to add endpoints when there are none", async () => {
  mocks.stats.endpoints.mockResolvedValue({ stackId: "shop", probing: false, endpoints: [endpoint({ checked: false, up: false })] });
  const stopped = render(<EndpointsCard />);
  expect((await screen.findByText(/Not probing: the stack has no container running/)).closest("[role=status]")).toBeTruthy();
  expect(screen.getByText("Not probing", { selector: "[data-slot=status-badge]" })).toBeTruthy();
  expect(screen.queryByText("HTTP 200")).toBeNull();
  stopped.unmount();

  mocks.stats.endpoints.mockResolvedValue({ stackId: "shop", probing: true, endpoints: [] });
  render(<EndpointsCard />);
  expect((await screen.findByText(/No endpoints found/)).textContent).toContain("stack's settings");
});

// ---- Docker disk use ----

const kind = (count: number, active: number, sizeBytes: number, reclaimableBytes: number) => ({ count, active, sizeBytes, reclaimableBytes });

const usage = {
  time: minutes(3), images: kind(12, 4, 5 * 1024 ** 3, 3 * 1024 ** 3), containers: kind(5, 3, 100 * 1024 ** 2, 0),
  volumes: kind(7, 6, 2 * 1024 ** 3, 1024 ** 3), buildCache: kind(40, 0, 1024 ** 3, 1024 ** 3),
  totalBytes: 8 * 1024 ** 3 + 100 * 1024 ** 2, reclaimableBytes: 5 * 1024 ** 3,
};

it("lists what Docker uses and what could be reclaimed, and offers cleaning up to whoever may", async () => {
  mocks.stats.diskUsage.mockResolvedValue(usage);
  mocks.allowed.prune = false;
  render(<DiskCard />);
  expect(await screen.findByText("Used by Docker")).toBeTruthy();
  const breakdown = screen.getByText("Breakdown").closest("details") as HTMLDetailsElement;
  expect(breakdown.open).toBe(false);
  fireEvent.click(screen.getByText("Breakdown"));
  expect(breakdown.open).toBe(true);
  const images = (await screen.findByText("Images")).closest("tr") as HTMLElement;
  expect(within(images).getByText("12 total, 4 in use")).toBeTruthy();
  expect(within(images).getByText("5.0 GB")).toBeTruthy();
  expect(within(images).getByText("3.0 GB")).toBeTruthy();
  const total = screen.getByText("Total").closest("tr") as HTMLElement;
  expect(within(total).getByText("8.1 GB")).toBeTruthy();
  expect(within(total).getByText("5.0 GB")).toBeTruthy();
  expect(screen.getByText(/Measured 3 min ago/)).toBeTruthy();
  // Cleaning up changes the host, so only admins are offered it.
  expect(screen.queryByRole("button")).toBeNull();
});

it("says what cleaning up removes and frees, and removes anonymous volumes only when asked", async () => {
  mocks.stats.diskUsage.mockResolvedValue({ ...usage, containers: kind(5, 3, 100 * 1024 ** 2, 50 * 1024 ** 2) });
  mocks.stats.pruneDocker.mockResolvedValue({ id: "job-1", title: "clean up Docker", status: "running" });
  render(<><DiskCard /><PluginDialogs /></>);
  fireEvent.click(await screen.findByRole("button", { name: "Clean up…" }));
  const dialog = await screen.findByRole("dialog", { name: "Clean up Docker" });
  const removed = within(within(dialog).getByRole("list", { name: "What is removed" }));
  const rows = removed.getAllByRole("listitem");
  const row = (name: string) => within(rows.find((item) => within(item).queryByText(name))!);
  expect(row("Stopped containers").getByText("(2)")).toBeTruthy();
  expect(row("Stopped containers").getByText("50.0 MB")).toBeTruthy();
  expect(row("Images no container uses").getByText("(8)")).toBeTruthy();
  expect(row("Images no container uses").getByText("3.0 GB")).toBeTruthy();
  expect(removed.getByText("Networks no container uses")).toBeTruthy();
  expect(row("Build cache nothing uses").getByText("1.0 GB")).toBeTruthy();
  expect(within(dialog).getByText(/4\.0 GB can be reclaimed without volumes/)).toBeTruthy();
  expect(within(dialog).getByText(/permanently deletes.*containers removed during cleanup.*Named volumes are kept/)).toBeTruthy();

  const volumes = within(dialog).getByRole("checkbox");
  expect(volumes.getAttribute("aria-checked")).toBe("false");
  fireEvent.click(volumes);
  fireEvent.click(within(dialog).getByRole("button", { name: "Clean up with volumes" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(mocks.stats.pruneDocker).toHaveBeenCalledWith(true);
});

it("says when Docker's disk use has not been measured, or is still being read", async () => {
  mocks.stats.diskUsage.mockResolvedValue(null);
  const unmeasured = render(<DiskCard />);
  expect(await screen.findByText(/Not measured yet/)).toBeTruthy();
  unmeasured.unmount();

  mocks.stats.diskUsage.mockReturnValue(new Promise(() => undefined));
  render(<DiskCard />);
  expect(screen.getByText("Loading…")).toBeTruthy();
});

// ---- All stacks ----

it("shows service counts and marks the live selection while the last overview still names the previous stack", async () => {
  render(<StacksCard activeStackId="shop" stacks={[
    { id: "shop", name: "Shop", active: false, containers: 4, running: 3, total: 4, unhealthy: 1 },
    { id: "blog", name: "Blog", active: true, containers: 0, running: 0, total: 0, unhealthy: 0 },
  ]} />);
  const shop = (await screen.findByText("Shop")).closest("li") as HTMLElement;
  expect(within(shop).getByText("Active")).toBeTruthy();
  expect(within(shop).getByText("3/4 running")).toBeTruthy();
  expect(within(shop).getByText("1 unhealthy")).toBeTruthy();
  const blog = screen.getByText("Blog").closest("li") as HTMLElement;
  expect(within(blog).getByText("Stopped")).toBeTruthy();
  expect(within(blog).queryByText("Active")).toBeNull();
  expect(within(blog).queryByText(/unhealthy/)).toBeNull();
});

it("says when there are no stacks", async () => {
  const { rerender } = render(<StacksCard stacks={[]} activeStackId="shop" />);
  expect(screen.getByRole("status").textContent).toContain("Loading");
  rerender(<StacksCard stacks={[]} />);
  expect(await screen.findByText("No stacks yet.")).toBeTruthy();
});

// ---- Activity ----

const activity = (id: number, kind: string, message: string, over = {}) => ({
  id, time: minutes(60 - id), kind, severity: "info", message, ...over,
});

it("shows the newest activity first with an icon and a relative time, and adds new items as they happen", async () => {
  mocks.activity.recent.mockResolvedValue([
    activity(3, "container.oom", "worker was killed for memory", { severity: "error" }),
    activity(2, "deploy.finished", "Rolled out v1.2", { severity: "success", status: "succeeded" }),
    activity(1, "overlay.switched", "Switched to overlay feature-x"),
  ]);
  render(<TimelineCard />);
  await screen.findByText("Rolled out v1.2");
  const rows = screen.getAllByRole("listitem");
  expect(rows.map((row) => row.getAttribute("data-kind"))).toEqual(["container.oom", "deploy.finished", "overlay.switched"]);
  expect(within(rows[0]).getByText("Error:", { exact: false })).toBeTruthy();
  expect(rows[0].querySelector("svg")).toBeTruthy();
  expect(within(rows[0]).getByText("57 min ago")).toBeTruthy();

  act(() => emit("activity.item", activity(4, "container.restarted", "api restarted", { time: new Date().toISOString(), severity: "warning" })));
  const updated = screen.getAllByRole("listitem");
  expect(updated).toHaveLength(4);
  expect(updated[0].textContent).toContain("api restarted");
  expect(within(updated[0]).getByText("just now")).toBeTruthy();
});

it("says since when an item that counts restarts began, and shows its new count in place", async () => {
  const since = new Date(Date.now() - 3 * 3_600_000).toISOString();
  const since24 = new Date(since).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  mocks.activity.recent.mockResolvedValue([
    activity(2, "container.restarted", "api restarted 3 times", { severity: "warning", count: 3, since }),
    activity(1, "container.restarted", "web restarted", { severity: "warning", count: 1, since }),
  ]);
  render(<TimelineCard />);
  await screen.findByText(`api restarted 3 times since ${since24}`);
  expect(screen.getByText("web restarted")).toBeTruthy();
  act(() => emit("activity.item", activity(2, "container.restarted", "api restarted 4 times", { severity: "warning", count: 4, since, time: new Date().toISOString() })));
  expect(screen.getAllByRole("listitem")).toHaveLength(2);
  expect(screen.getByText(`api restarted 4 times since ${since24}`)).toBeTruthy();
});

it("shows a page of activity and more on request, and says when nothing has happened", async () => {
  mocks.activity.recent.mockResolvedValue(Array.from({ length: 30 }, (_, i) => activity(30 - i, "job.started", `Started: job ${30 - i}`)));
  const { unmount } = render(<TimelineCard />);
  await screen.findByText("Started: job 30");
  expect(screen.getAllByRole("listitem")).toHaveLength(5);
  fireEvent.click(screen.getByRole("button", { name: "Show more (25)" }));
  expect(screen.getAllByRole("listitem")).toHaveLength(17);
  fireEvent.click(screen.getByRole("button", { name: "Show less" }));
  expect(screen.getAllByRole("listitem")).toHaveLength(5);
  unmount();

  mocks.activity.recent.mockResolvedValue([]);
  render(<TimelineCard />);
  expect(await screen.findByText(/Nothing has happened/)).toBeTruthy();
});
