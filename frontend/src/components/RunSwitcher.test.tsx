// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api, type SettingsView } from "@/lib/api";
import { RunSwitcher } from "./RunSwitcher";
import { asAdmin } from "@/test/permissions";

asAdmin();

vi.mock("@/lib/api", () => ({ api: { useOverlay: vi.fn(), repoNames: vi.fn() } }));

const settings: SettingsView = {
  workspaceRoot: "/work", activeStackId: "dev", stacks: [], activeOverlayId: "login", previousOverlayId: "",
  overlays: [{ id: "login", lastActive: 200 }, { id: "billing", lastActive: 100 }, { id: "fresh", lastActive: 0 }],
};
const job = { id: "j", status: "running" as const, title: "activate", startedAt: "", endedAt: "" };

it("lists overlays by recent use and switches with one choice", async () => {
  vi.mocked(api.useOverlay).mockResolvedValue(job);
  render(<RunSwitcher settings={settings} onShowOverlays={() => undefined} />);
  await userEvent.click(screen.getByRole("button", { name: /Running from login/ }));
  const items = (await screen.findAllByRole("menuitem")).map((item) => item.textContent);
  expect(items.slice(0, 5)).toEqual([
    "Back to Main checkouts", "Main checkouts", expect.stringContaining("login"), expect.stringContaining("billing"), "fresh",
  ]);
  await userEvent.click(screen.getByRole("menuitem", { name: /billing/ }));
  expect(api.useOverlay).toHaveBeenCalledWith("billing");
  expect(await screen.findByRole("button", { name: /Switching to billing/ })).toBeTruthy();
});

it("goes back to the main checkouts", async () => {
  vi.mocked(api.useOverlay).mockClear().mockResolvedValue(job);
  render(<RunSwitcher settings={settings} onShowOverlays={() => undefined} />);
  await userEvent.click(screen.getByRole("button", { name: /Running from login/ }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Back to Main checkouts" }));
  expect(api.useOverlay).toHaveBeenCalledWith("");
});

it("offers a temporary overlay, and lists a running one only as the current run with an end button", async () => {
  vi.mocked(api.useOverlay).mockClear();
  const idle: SettingsView = { ...settings, activeOverlayId: "", previousOverlayId: "" };
  const { unmount } = render(<RunSwitcher settings={idle} onShowOverlays={() => undefined} />);
  await userEvent.click(screen.getByRole("button", { name: /Running from Main checkouts/ }));
  expect(await screen.findByRole("menuitem", { name: "New temporary overlay…" })).toBeTruthy();
  unmount();

  const temporary: SettingsView = {
    ...settings, activeOverlayId: "temp-feature-a", previousOverlayId: "login",
    overlays: [{ id: "temp-feature-a", lastActive: 300, temporary: true, returnTo: "login" }, ...settings.overlays],
  };
  render(<RunSwitcher settings={temporary} onShowOverlays={() => undefined} />);
  expect(screen.getByRole("button", { name: "End temporary overlay" })).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: /Temporary overlay temp-feature-a/ }));
  const items = (await screen.findAllByRole("menuitem")).map((item) => item.textContent);
  expect(items.some((text) => text?.includes("temp-feature-a"))).toBe(false);
  expect(items).not.toContain("New temporary overlay…");
  expect(items[0]).toBe("Back to login");
});
