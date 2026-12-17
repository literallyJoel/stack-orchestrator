// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { appUpdateApi, clientPluginApi, type AppUpdates } from "@/lib/api";
import { deferred, emit } from "@/test/events";
import { AppUpdateNotice, AppUpdateSettings } from "./AppUpdate";

vi.mock("@/lib/host", async () => ({
  kind: "desktop",
  onEvent: (await import("@/test/events")).onEvent,
  openURL: vi.fn(),
  capabilities: { updates: true },
}));
vi.mock("@/lib/api", () => ({
  appUpdateApi: { notes: vi.fn().mockResolvedValue([]), state: vi.fn(), check: vi.fn(), install: vi.fn() },
  clientPluginApi: { appUpdate: vi.fn() },
}));

const current: AppUpdates = { version: "v0.4.0", latest: "v0.4.0", url: "https://example.test/v0.4.0", available: false, development: false };
const newer: AppUpdates = { version: "v0.4.0", latest: "v0.5.0", url: "https://example.test/v0.5.0", available: true, development: false };

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  vi.mocked(appUpdateApi.state).mockResolvedValue(current);
  vi.mocked(clientPluginApi.appUpdate).mockResolvedValue(null);
});

it("offers nothing to update in a development build", async () => {
  vi.mocked(appUpdateApi.state).mockResolvedValue({ ...current, latest: "", url: "", development: true, version: "3f2a9c1" });
  render(<AppUpdateSettings />);
  expect(await screen.findByText(/development build/)).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
});

it("checks on demand, and offers the update it finds", async () => {
  const user = userEvent.setup();
  render(<AppUpdateSettings />);
  expect(await screen.findByText("Stack Orchestrator is up to date.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Update and restart" })).toBeNull();

  vi.mocked(appUpdateApi.check).mockRejectedValueOnce(new Error("offline"));
  await user.click(screen.getByRole("button", { name: "Check now" }));
  expect((await screen.findByRole("alert")).textContent).toBe("Couldn’t check for updates: offline");

  vi.mocked(appUpdateApi.check).mockResolvedValueOnce(newer);
  await user.click(screen.getByRole("button", { name: "Check now" }));
  expect(await screen.findByText("v0.5.0 is available.")).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("button", { name: "Update and restart" })).toBeTruthy();
});

it("warns which plugins the update would stop, and what fixes each, before updating", async () => {
  vi.mocked(appUpdateApi.state).mockResolvedValue(newer);
  vi.mocked(clientPluginApi.appUpdate).mockResolvedValue({
    version: "0.5.0", desktopApi: "0.2.0",
    plugins: [{ id: "ssh", name: "SSH", fix: "0.3.0" }, { id: "hello", name: "Hello", fix: "" }],
  });
  render(<AppUpdateSettings />);
  const warning = within(await screen.findByRole("list"));
  expect(screen.getByText("Stack Orchestrator v0.5.0 would stop these plugins from working")).toBeTruthy();
  expect(clientPluginApi.appUpdate).toHaveBeenCalledWith("v0.5.0");
  expect(warning.getByText("SSH: update it to 0.3.0 before updating the app.")).toBeTruthy();
  expect(warning.getByText("Hello: no version supports the new app yet, so wait before updating.")).toBeTruthy();
});

it("shows the update while it runs, and a failure with the release page to download it from", async () => {
  const user = userEvent.setup();
  vi.mocked(appUpdateApi.state).mockResolvedValue(newer);
  let fail!: (e: Error) => void;
  vi.mocked(appUpdateApi.install).mockReturnValue(new Promise((_, reject) => { fail = reject; }) as ReturnType<typeof appUpdateApi.install>);
  render(<AppUpdateSettings />);
  await user.click(await screen.findByRole("button", { name: "Update and restart" }));
  expect(appUpdateApi.install).toHaveBeenCalledWith("v0.5.0");
  expect((screen.getByRole("button", { name: "Updating to v0.5.0…" }) as HTMLButtonElement).disabled).toBe(true);

  await act(async () => fail(new Error("Stack Orchestrator cannot update itself, because it cannot change /opt/so")));
  const alert = within(screen.getByRole("alert"));
  expect(alert.getByText(/cannot change \/opt\/so/)).toBeTruthy();
  expect(alert.getByRole("link", { name: "Download v0.5.0 from its release page" }).getAttribute("href")).toBe(newer.url);
  expect((screen.getByRole("button", { name: "Update and restart" }) as HTMLButtonElement).disabled).toBe(false);
});

it("tells of a new release under the navigation until dismissed, and again for the next one", async () => {
  const user = userEvent.setup();
  const { unmount } = render(<AppUpdateNotice />);
  await act(async () => {});
  expect(screen.queryByRole("status")).toBeNull();

  act(() => emit("app:update", newer));
  expect(await screen.findByText("v0.4.0 → v0.5.0")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update…" }));
  expect(await screen.findByRole("dialog", { name: "Update Stack Orchestrator" })).toBeTruthy();
  await user.keyboard("{Escape}");

  await user.click(screen.getByRole("button", { name: "Don’t remind me about v0.5.0" }));
  expect(screen.queryByText("v0.4.0 → v0.5.0")).toBeNull();
  unmount();
  vi.mocked(appUpdateApi.state).mockResolvedValue(newer);
  render(<AppUpdateNotice />);
  await act(async () => {});
  expect(screen.queryByText("v0.4.0 → v0.5.0")).toBeNull();

  act(() => emit("app:update", { ...newer, latest: "v0.6.0" }));
  expect(await screen.findByText("v0.4.0 → v0.6.0")).toBeTruthy();
});

it("opens the changelog by keyboard and shows skipped versions in the update dialog", async () => {
  const user = userEvent.setup();
  vi.mocked(appUpdateApi.state).mockResolvedValue(newer);
  vi.mocked(appUpdateApi.notes).mockResolvedValue([
    { version: "0.5.0", date: "2026-12-15", url: newer.url, body: "### Features\n* **git:** Show changes ([#12](https://github.com/org/app/pull/12))" },
    { version: "0.4.1", date: "2026-12-12", url: "https://example.test/v0.4.1", body: "### Bug Fixes\n* Keep my settings" },
  ]);
  render(<AppUpdateNotice />);
  const trigger = await screen.findByRole("button", { name: "v0.4.0 → v0.5.0" });
  expect(appUpdateApi.notes).not.toHaveBeenCalled();
  await user.tab();
  expect(document.activeElement).toBe(trigger);
  expect(await screen.findByText("Keep my settings")).toBeTruthy();
  expect(screen.getByText("git:")).toBeTruthy();
  expect(screen.getByRole("link", { name: "#12" }).getAttribute("href")).toBe("https://github.com/org/app/pull/12");
  expect(appUpdateApi.notes).toHaveBeenCalledWith("", "v0.4.0", "v0.5.0");
  await user.keyboard("{Escape}");
  expect(screen.queryByText("Keep my settings")).toBeNull();
  await user.click(trigger);
  expect(await screen.findByText("Features")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update…" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(await dialog.findByText("Keep my settings")).toBeTruthy();
  const [latest, skipped] = dialog.getAllByRole("article");
  expect(within(latest).getByRole("link", { name: "v0.5.0" }).getAttribute("href")).toBe(newer.url);
  expect(within(skipped).getByRole("link", { name: "v0.4.1" }).getAttribute("href")).toBe("https://example.test/v0.4.1");
  expect(appUpdateApi.install).not.toHaveBeenCalled();
});

it("keeps the release link and the update action when notes cannot be loaded", async () => {
  vi.mocked(appUpdateApi.state).mockResolvedValue(newer);
  vi.mocked(appUpdateApi.notes).mockRejectedValueOnce(new Error("offline"));
  render(<AppUpdateSettings />);
  expect((await screen.findByRole("link", { name: "Release notes" })).getAttribute("href")).toBe(newer.url);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByText("What’s new")).toBeNull();
  expect(screen.getByRole("button", { name: "Update and restart" })).toBeTruthy();
});

it("keeps a new release reported before the initial read finishes", async () => {
  const initial = deferred<AppUpdates>();
  vi.mocked(appUpdateApi.state).mockReturnValueOnce(initial.promise as ReturnType<typeof appUpdateApi.state>);
  render(<AppUpdateNotice />);
  act(() => emit("app:update", newer));
  await act(async () => initial.resolve(current));
  expect(screen.getByText("v0.4.0 → v0.5.0")).toBeTruthy();
});
