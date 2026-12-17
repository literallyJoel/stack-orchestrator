// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api, type SettingsView } from "@/lib/api";
import { RunSwitcher } from "./RunSwitcher";

vi.mock("@/lib/api", () => ({ api: { useOverlay: vi.fn() } }));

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
