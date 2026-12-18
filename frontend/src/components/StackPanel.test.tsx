// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { PluginsContext, PlacementsContext, type Placed } from "@/plugins/placements";
import { handleNavigation } from "@/plugins/navigation";
import { api, type PluginInfo, type Stack } from "@/lib/api";
import { StackPanel } from "./StackPanel";
import { asAdmin } from "@/test/permissions";
import { deferred } from "@/test/events";
import { can } from "@/lib/host";

asAdmin();

vi.mock("@/lib/api", () => ({
  api: {
    stackServices: vi.fn(), stackLogs: vi.fn(), stackStatus: vi.fn(), serviceUpdates: vi.fn(), composeProfiles: vi.fn(),
    stackCheckouts: vi.fn(() => Promise.resolve([])),
    serviceRepoStatus: vi.fn(), updateServiceRepos: vi.fn(), updateAndRestart: vi.fn(),
  },
}));

const stack: Stack = { id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {} };

beforeEach(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: [], image: "nginx" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({});
  vi.mocked(api.composeProfiles).mockResolvedValue([]);
});
afterEach(() => vi.unstubAllGlobals());

it("only reports a missing container after Docker confirms it", async () => {
  const checking = deferred<void>();
  vi.mocked(api.stackStatus).mockImplementationOnce(async () => {
    await checking.promise;
    throw new Error("Docker offline");
  }).mockResolvedValueOnce([]);
  const user = userEvent.setup();
  render(<StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />);

  const details = await screen.findByRole("region", { name: "web details" });
  expect(within(details).getByText("Checking…")).toBeTruthy();
  expect(screen.queryAllByText("Not created")).toHaveLength(0);

  await act(async () => checking.resolve());
  expect(screen.getByRole("alert").textContent).toContain("Couldn’t read container status from Docker");
  await user.click(screen.getByText("Technical details"));
  expect(screen.getByText("Docker offline")).toBeTruthy();
  expect(screen.getByRole("button", { name: /web Unavailable/ })).toBeTruthy();
  expect(within(details).getByText("Unavailable")).toBeTruthy();
  expect(screen.queryAllByText("Not created")).toHaveLength(0);

  await user.click(screen.getByRole("button", { name: "Table view" }));
  expect(within(screen.getByRole("table")).getByText("Unavailable")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await within(screen.getByRole("table")).findByText("Not created")).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("distinguishes a failed Compose service lookup from an empty stack", async () => {
  vi.mocked(api.stackServices).mockRejectedValueOnce(new Error("Invalid compose.yaml")).mockResolvedValueOnce([]);
  render(<StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />);

  expect((await screen.findByRole("alert")).textContent).toContain("Couldn’t load services");
  expect(screen.queryByText("This stack defines no services.")).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await screen.findByText("This stack defines no services.")).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("shows viewers logs without restart or build controls", async () => {
  vi.mocked(can).mockImplementation((method) => method === "StackService.Logs");
  render(<StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />);
  expect(await screen.findByRole("button", { name: "View logs" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Restart|Build|Start|Stop/ })).toBeNull();
});

it("preserves the selected service when pinning and restores the pinned order on reopening", async () => {
  const storage = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
  });
  vi.mocked(api.stackServices).mockResolvedValue([
    { name: "web", repos: [], image: "nginx" },
    { name: "cache", repos: [], image: "redis" },
    { name: "constructor", repos: [], image: "" },
  ]);
  const taggedStack = {
    ...stack,
    serviceTags: { web: ["Frontend"], cache: ["Backend"] },
  };
  const panel = <StackPanel workspaceRoot="/work" stack={taggedStack} onTagsChanged={() => undefined} />;
  const first = render(panel);
  expect(await screen.findByRole("region", { name: "cache details" })).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: "Pin Frontend" }));
  expect(screen.getByRole("region", { name: "cache details" })).toBeTruthy();
  first.unmount();
  render(panel);
  expect(await screen.findByRole("region", { name: "web details" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Pin Frontend" }).getAttribute("aria-pressed")).toBe("true");
});

it("selects a visible copy when a group closes and clears hidden details when all groups close", async () => {
  const user = userEvent.setup();
  const taggedStack = { ...stack, serviceTags: { web: ["Client", "Team/Web"] } };
  render(<StackPanel workspaceRoot="/work" stack={taggedStack} onTagsChanged={() => undefined} />);
  await user.click(await screen.findByRole("button", { name: "Client" }));
  expect(screen.getByRole("button", { name: /\bweb\b/, pressed: true }).closest("[inert]")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Team" }));
  expect(screen.queryByRole("region", { name: "web details" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Client" }));
  expect(screen.getByRole("region", { name: "web details" })).toBeTruthy();
});

it("uses Update for hot reload and keeps Update and restart in the split menu", async () => {
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: ["repo"], image: "nginx" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([{ name: "web", service: "web", state: "running", status: "Up" }]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({ web: [{ repo: "repo", behind: 1, subjects: ["Fix CSS"] }] });
  const repo = {
    name: "repo", path: "/work/repo", branch: "main", ahead: 0, behind: 1, conflicted: 0, changed: 0,
    worktrees: [], hasRemote: true, upstream: "origin/main", upstreamGone: false, fetchedAt: 0,
  };
  vi.mocked(api.serviceRepoStatus).mockResolvedValue([repo]);
  const job = { id: "j", status: "running" as const, title: "Update web", startedAt: "", endedAt: "" };
  vi.mocked(api.updateServiceRepos).mockResolvedValue(job);
  vi.mocked(api.updateAndRestart).mockResolvedValue(job);
  const user = userEvent.setup();
  render(<StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />);

  expect(await screen.findByText("Update available · repo")).toBeTruthy();
  await user.click(await screen.findByRole("button", { name: "Update" }));
  await user.click(within(await screen.findByRole("dialog", { name: "Update web?" })).getByRole("button", { name: "Update" }));
  expect(api.updateServiceRepos).toHaveBeenCalledWith("dev", "web", [repo]);
  expect(api.updateAndRestart).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: "Update options" }));
  await user.click(await screen.findByRole("menuitem", { name: "Update and restart" }));
  await user.click(within(await screen.findByRole("dialog", { name: "Update and restart web?" })).getByRole("button", { name: "Update and restart" }));
  expect(api.updateAndRestart).toHaveBeenCalledWith("dev", "web", [repo]);
});

it("tags services in the list with the overlay they run from", async () => {
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: ["web"], image: "" }, { name: "db", repos: [], image: "postgres" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([
    { name: "dev-web-1", service: "web", state: "running", status: "Up", overlay: "feature" },
    { name: "dev-db-1", service: "db", state: "running", status: "Up 5 seconds (health: starting)" },
  ]);
  render(<StackPanel workspaceRoot="/work" stack={stack} activeOverlayId="feature" onTagsChanged={() => undefined} />);

  const badges = await screen.findAllByTitle("Running from overlay feature");
  expect(badges.map((badge) => [badge.closest(".service-list-item")?.textContent, badge.textContent])).toEqual([["webfeatureRunning", "feature"]]);
  expect(screen.getByTitle("Up 5 seconds (health: starting)").textContent).toBe("Starting");

  await userEvent.click(screen.getByText("db"));
  const details = await screen.findByRole("region", { name: "db details" });
  expect(within(details).getByText("Up 5 seconds")).toBeTruthy();
  expect(within(details).getByText("Health check starting")).toBeTruthy();
});

it("routes both log buttons to a ready viewer and falls back to Compose when it becomes unavailable", async () => {
  const user = userEvent.setup();
  const open = vi.fn();
  const stop = handleNavigation(open);
  vi.mocked(api.stackStatus).mockResolvedValue([{ name: "web", service: "web", state: "running", status: "Up" }]);
  vi.mocked(api.stackLogs).mockResolvedValue({ id: "job", status: "running", title: "Logs", startedAt: "", endedAt: "" });
  const plugins = (message: string) => [{ id: "reader", enabled: true, state: "running", message }] as PluginInfo[];
  const placements = [
    { plugin: "reader", id: "show", slot: "service.logs", page: "list" },
    { plugin: "reader", id: "list", slot: "page" },
  ] as Placed[];
  const panel = (warning: string) => (
    <PluginsContext.Provider value={plugins(warning)}>
      <PlacementsContext.Provider value={placements}>
        <StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />
      </PlacementsContext.Provider>
    </PluginsContext.Provider>
  );
  try {
    const result = render(panel(""));
    await user.click(await screen.findByRole("button", { name: "View logs" }));
    expect(open).toHaveBeenCalledWith({ page: "reader.list", params: { stack: "dev", service: "web" } });
    expect(api.stackLogs).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Compose logs" }));
    expect(api.stackLogs).toHaveBeenCalledWith("dev", "web");
    await user.click(screen.getByRole("button", { name: "Table view" }));
    await user.click(screen.getByRole("button", { name: "Logs for web" }));
    expect(open).toHaveBeenCalledTimes(2);
    result.rerender(panel("Waiting for setup"));
    await user.click(screen.getByRole("button", { name: "Logs for web" }));
    expect(api.stackLogs).toHaveBeenCalledTimes(2);
  } finally {
    stop();
  }
});
