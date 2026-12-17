// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type WorktreeStatus } from "@/lib/api";
import { can } from "@/lib/host";
import { asAdmin } from "@/test/permissions";
import OverlaysPanel from "./OverlaysPanel";

asAdmin();

beforeEach(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  vi.spyOn(api, "orphanedOverlays").mockResolvedValue([]);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function checkout(second: Partial<WorktreeStatus>, first: Partial<WorktreeStatus> = {}) {
  const repos = ["store", "api"].map((repo) => ({ repo, branch: "review" }));
  const worktrees = repos.map(({ repo, branch }, i) => ({
    repo, branch, path: `/worktrees/${repo}`, exists: true, landing: { merged: true }, changed: 0,
    ...(i === 0 ? first : second),
  }));
  return {
    id: "checkout", active: false, env: {}, lastActive: 0, services: [], repos, worktrees,
  };
}

async function showOverlay(second: Partial<WorktreeStatus>, first: Partial<WorktreeStatus> = {}) {
  vi.spyOn(api, "overlays").mockResolvedValue([checkout(second, first)]);
  render(<OverlaysPanel />);
  await screen.findByRole("region", { name: "checkout details" });
  return within(screen.getByRole("button", { name: /checkout/ }));
}

it("reveals the saved ID after creating an overlay outside the current search", async () => {
  const user = userEvent.setup();
  const previous = checkout({});
  const saved = { ...previous, id: "feature--review" };
  const overlays = vi.spyOn(api, "overlays").mockResolvedValue([previous]);
  vi.spyOn(api, "repoNames").mockResolvedValue(["api"]);
  vi.spyOn(api, "repoBranches").mockResolvedValue([]);
  vi.spyOn(api, "saveOverlay").mockResolvedValue(saved.id);
  render(<OverlaysPanel />);
  const search = await screen.findByRole<HTMLInputElement>("searchbox", { name: "Search overlays" });
  await user.type(search, "checkout");
  await user.click(screen.getByRole("button", { name: "New overlay" }));
  await user.type(await screen.findByLabelText("Name"), "Feature/Review");
  await user.click(await screen.findByRole("checkbox", { name: "api" }));
  await user.type(screen.getByRole("combobox", { name: "Branch for api" }), "review");
  await user.keyboard("{Enter}");
  overlays.mockResolvedValue([previous, saved]);
  await user.click(screen.getByRole("button", { name: "Create overlay" }));
  expect(await screen.findByRole("region", { name: "feature--review details" })).toBeTruthy();
  expect(search.value).toBe("");
});

it.each([
  { landing: { upstreamGone: true } },
  { exists: false },
  { error: "Unable to read checkout" },
  { branch: "another-branch" },
])("does not mark the overlay as merged when a branch is unverified (%o)", async (status) => {
  const entry = await showOverlay(status);
  expect(entry.queryByText("Merged")).toBeNull();
  expect(screen.queryByRole("region", { name: "Ready to clean up" })).toBeNull();
});

it("offers a single removal action when every checkout is merged and clean", async () => {
  const user = userEvent.setup();
  const entry = await showOverlay({});
  expect(entry.getByText("Merged")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Manage overlay" }));
  await screen.findByRole("button", { name: "Delete overlay" });
  expect(screen.getAllByRole("button", { name: "Remove worktrees" })).toHaveLength(1);
});

it("keeps local changes out of cleanup suggestions even after merging", async () => {
  const user = userEvent.setup();
  await showOverlay({ changed: 1 });
  expect(screen.queryByRole("region", { name: "Ready to clean up" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Manage overlay" }));
  expect(await screen.findByRole("button", { name: "Remove worktrees" })).toBeTruthy();
});

it("omits removal for an overlay without worktrees", async () => {
  const user = userEvent.setup();
  await showOverlay({ exists: false }, { exists: false });
  await user.click(screen.getByRole("button", { name: "Manage overlay" }));
  await screen.findByRole("button", { name: "Delete overlay" });
  expect(screen.queryByRole("button", { name: "Remove worktrees" })).toBeNull();
});

it("keeps deletion and worktree removal permissions independent", async () => {
  const user = userEvent.setup();
  vi.mocked(can).mockImplementation((method) => method === "OverlayService.Delete");
  await showOverlay({ changed: 1 });
  await user.click(screen.getByRole("button", { name: "Manage overlay" }));
  await screen.findByRole("button", { name: "Delete overlay" });
  expect(screen.queryByRole("button", { name: "Remove worktrees" })).toBeNull();
});
