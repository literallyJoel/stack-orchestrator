// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { serverApi, type ServerUpdates } from "@/lib/api";
import { callAfresh } from "@/lib/host";
import { closeServerUpdate } from "@/lib/serverUpdate";
import { emit } from "@/test/events";
import { ServerUpdateDialog } from "./ServerUpdate";
import { ServerUpdateNotice } from "./ServerUpdateNotice";

const host = vi.hoisted(() => ({ kind: "web" as "web" | "desktop", allowed: true }));
vi.mock("@/lib/host", async () => ({
  onEvent: (await import("@/test/events")).onEvent,
  openURL: vi.fn(),
  callAfresh: vi.fn(),
  get kind() { return host.kind; },
  can: (method: string) => host.allowed && method === "ServerService.Update",
}));
vi.mock("@/lib/api", () => ({ serverApi: { notes: vi.fn().mockResolvedValue([]), updates: vi.fn(), info: vi.fn(), update: vi.fn() } }));

const current: ServerUpdates = { version: "v0.4.0", latest: "v0.4.0", url: "https://example.test/v0.4.0", available: false };
const newer: ServerUpdates = { version: "v0.4.0", latest: "v0.5.0", url: "https://example.test/v0.5.0", available: true };
const info = (runningJobs: number) => ({ version: "v0.4.0", host: "vps", appDir: "", startedAt: "", clients: 1, runningJobs });

beforeEach(() => {
  host.kind = "web";
  host.allowed = true;
  vi.clearAllMocks();
  vi.mocked(serverApi.updates).mockResolvedValue(current);
});
afterEach(() => {
  act(() => closeServerUpdate());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** Shows the notice for a newer release, confirms the update, and returns the progress dialog. */
async function confirmUpdate(user: ReturnType<typeof userEvent.setup>) {
  vi.mocked(serverApi.updates).mockResolvedValue(newer);
  render(<><ServerUpdateNotice /><ServerUpdateDialog /></>);
  await user.click(await screen.findByRole("button", { name: "Update server" }));
  const confirm = screen.getByRole("dialog", { name: "Update the server" });
  expect(within(confirm).getByText("v0.4.0")).toBeTruthy();
  expect(within(confirm).getByText("v0.5.0")).toBeTruthy();
  expect(within(confirm).getByText("Release notes")).toBeTruthy();
  await user.click(within(confirm).getByRole("button", { name: "Update server" }));
  return screen.findByRole("dialog", { name: /server/ });
}

const step = (label: string) => screen.getByText(label).closest("li")!;

it("says nothing while the server runs the latest release", async () => {
  render(<ServerUpdateNotice />);
  await act(async () => {});
  expect(screen.queryByRole("status")).toBeNull();
});

it("shows a newer release as the server finds one", async () => {
  render(<ServerUpdateNotice />);
  await act(async () => {});
  expect(screen.queryByRole("status")).toBeNull();
  act(() => emit("server:update", newer));
  expect(await screen.findByText("v0.4.0 → v0.5.0")).toBeTruthy();
});

it("updates the server once confirmed and waits for it to come back on the new version", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  vi.mocked(serverApi.info).mockResolvedValue(info(0));
  vi.mocked(serverApi.update).mockResolvedValue({ version: "v0.5.0", restart: "systemd service" });
  // The old server answers once more before it restarts.
  vi.mocked(callAfresh).mockResolvedValueOnce(info(0)).mockResolvedValue({ ...info(0), version: "v0.5.0" });

  const dialog = await confirmUpdate(user);
  await act(() => vi.advanceTimersByTimeAsync(2000));

  expect(within(dialog).getByRole("heading", { name: "Server updated" })).toBeTruthy();
  expect(within(dialog).getByText("vps now runs v0.5.0.")).toBeTruthy();
  expect(step("Check the server and its jobs").dataset.state).toBe("done");
  expect(step("Download and verify v0.5.0, then install it").textContent).toContain("Restarting: systemd service.");
  expect(step("Reconnect and confirm the version").textContent).toContain("It runs v0.5.0.");
  expect(callAfresh).toHaveBeenCalledWith("ServerService.Info");
  // The page's own connection went with the old server.
  expect(within(dialog).queryByRole("button", { name: "Try again" })).toBeNull();
  const reload = vi.fn();
  vi.stubGlobal("location", { reload });
  await user.click(within(dialog).getByRole("button", { name: "Reload the page" }));
  expect(reload).toHaveBeenCalled();
});

it("says that jobs are running instead of updating", async () => {
  const user = userEvent.setup();
  vi.mocked(serverApi.info).mockResolvedValue(info(2));

  const dialog = await confirmUpdate(user);

  expect(await within(dialog).findByRole("alert")).toHaveProperty("textContent", expect.stringContaining("Jobs are running on vps"));
  expect(step("Check the server and its jobs").dataset.state).toBe("failed");
  expect(serverApi.update).not.toHaveBeenCalled();
  expect(within(dialog).getByRole("button", { name: "Try again" })).toBeTruthy();
});

it("is for a browser's admin only, and does not ask anyone else", async () => {
  host.allowed = false;
  render(<ServerUpdateNotice />);
  host.kind = "desktop";
  host.allowed = true;
  render(<ServerUpdateNotice />);
  await act(async () => {});
  expect(serverApi.updates).not.toHaveBeenCalled();
  expect(screen.queryByRole("status")).toBeNull();
});

it("loads notes from the server on demand before a browser update", async () => {
  const user = userEvent.setup();
  vi.mocked(serverApi.updates).mockResolvedValue(newer);
  vi.mocked(serverApi.notes).mockResolvedValue([{ version: "0.5.0", date: "", url: newer.url, body: "### Features\n* One-click updates" }]);
  render(<ServerUpdateNotice />);
  await user.click(await screen.findByRole("button", { name: "v0.4.0 → v0.5.0" }));
  expect(await screen.findByText("One-click updates")).toBeTruthy();
  expect(serverApi.notes).toHaveBeenCalledWith("", "v0.4.0", "v0.5.0");
  expect(serverApi.update).not.toHaveBeenCalled();
});
