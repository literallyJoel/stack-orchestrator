// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { api, type Stack } from "@/lib/api";
import { StackPanel } from "./StackPanel";
import { asAdmin } from "@/test/permissions";
import { can } from "@/lib/host";

asAdmin();

vi.mock("@/lib/api", () => ({
  api: {
    stackServices: vi.fn(), stackStatus: vi.fn(), serviceUpdates: vi.fn(), composeProfiles: vi.fn(),
    stackCheckouts: vi.fn(() => Promise.resolve([])),
    serviceRepoStatus: vi.fn(), updateServiceRepos: vi.fn(), updateAndRestart: vi.fn(),
  },
}));

afterEach(() => vi.unstubAllGlobals());

it("shows viewers logs without restart or build controls", async () => {
  vi.mocked(can).mockImplementation((method) => method === "StackService.Logs");
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: [], image: "nginx" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({});
  const stack: Stack = {
    id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {}, serviceTags: {},
  };
  render(<StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />);
  expect(await screen.findByRole("button", { name: "View logs" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Restart|Build|Start|Stop/ })).toBeNull();
});

it("preserves the selected service when pinning and restores the pinned order on reopening", async () => {
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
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
  vi.mocked(api.stackStatus).mockResolvedValue([]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({});
  vi.mocked(api.composeProfiles).mockResolvedValue([]);
  const stack: Stack = {
    id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {},
    serviceTags: { web: ["Frontend"], cache: ["Backend"] },
  };
  const panel = <StackPanel workspaceRoot="/work" stack={stack} onTagsChanged={() => undefined} />;
  const first = render(panel);
  expect(await screen.findByRole("region", { name: "cache details" })).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: "Pin Frontend" }));
  expect(screen.getByRole("region", { name: "cache details" })).toBeTruthy();
  first.unmount();
  render(panel);
  expect(await screen.findByRole("region", { name: "web details" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Pin Frontend" }).getAttribute("aria-pressed")).toBe("true");
});

it("uses Update for hot reload and keeps Update and restart in the split menu", async () => {
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: ["repo"], image: "nginx" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([{ name: "web", service: "web", state: "running", status: "Up" }]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({ web: [{ repo: "repo", behind: 1, subjects: ["Fix CSS"] }] });
  vi.mocked(api.composeProfiles).mockResolvedValue([]);
  const repo = {
    name: "repo", path: "/work/repo", branch: "main", ahead: 0, behind: 1, conflicted: 0, changed: 0,
    worktrees: [], hasRemote: true, fetchedAt: 0,
  };
  vi.mocked(api.serviceRepoStatus).mockResolvedValue([repo]);
  const job = { id: "j", status: "running" as const, title: "Update web", startedAt: "", endedAt: "" };
  vi.mocked(api.updateServiceRepos).mockResolvedValue(job);
  vi.mocked(api.updateAndRestart).mockResolvedValue(job);
  const stack: Stack = { id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {} };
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
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  vi.mocked(api.stackServices).mockResolvedValue([{ name: "web", repos: ["web"], image: "" }, { name: "db", repos: [], image: "postgres" }]);
  vi.mocked(api.stackStatus).mockResolvedValue([
    { name: "dev-web-1", service: "web", state: "running", status: "Up", overlay: "feature" },
    { name: "dev-db-1", service: "db", state: "running", status: "Up 5 seconds (health: starting)" },
  ]);
  vi.mocked(api.serviceUpdates).mockResolvedValue({});
  vi.mocked(api.composeProfiles).mockResolvedValue([]);
  const stack: Stack = { id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {} };
  render(<StackPanel workspaceRoot="/work" stack={stack} activeOverlayId="feature" onTagsChanged={() => undefined} />);

  const badges = await screen.findAllByTitle("Running from overlay feature");
  expect(badges.map((badge) => [badge.closest(".service-list-item")?.textContent, badge.textContent])).toEqual([["webfeatureRunning", "feature"]]);
  expect(screen.getByTitle("Up 5 seconds (health: starting)").textContent).toBe("Starting");

  await userEvent.click(screen.getByText("db"));
  const details = await screen.findByRole("region", { name: "db details" });
  expect(within(details).getByText("Up 5 seconds")).toBeTruthy();
  expect(within(details).getByText("Health check starting")).toBeTruthy();
});
