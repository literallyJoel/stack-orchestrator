// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { api, type PluginPlacement } from "@/lib/api";
import { can } from "@/lib/host";
import type { OverlaySource } from "@/sdk";
import { PlacementsContext, type Placed } from "@/plugins/placements";
import { asAdmin } from "@/test/permissions";
import { OverlayDialog } from "./OverlayDialog";
import { TemporaryOverlayDialog } from "./TemporaryOverlay";

asAdmin();

vi.mock("@/lib/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api")>()),
  api: { repoNames: vi.fn(), repoBranches: vi.fn(), fetchRepo: vi.fn(), saveOverlay: vi.fn(), startTemporaryOverlay: vi.fn() },
}));

// A source plugin's component, which the app would import from its chunks:
// it picks the same branch in two repos.
const picked: OverlaySource = { name: "feat-login", repos: [{ repo: "api", branch: "feat/login" }, { repo: "web", branch: "feat/login" }] };
const components: Record<string, React.ComponentType<{ onPick: (source: OverlaySource) => void }>> = {
  BranchSet: ({ onPick }) => <button type="button" onClick={() => onPick(picked)}>Use feat/login</button>,
};
vi.mock("@/plugins/loader", () => ({ pluginComponent: (p: { component: string }) => components[p.component] }));

const source: Placed = {
  id: "branchSet", slot: "overlay.source", component: "BranchSet", label: "Branch set…", description: "", order: null,
  display: "", columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "",
  plugin: "git", version: "0.1.0",
} satisfies PluginPlacement & Placed;

const job = { id: "j1", status: "running" as const, title: "temporary overlay", startedAt: "", endedAt: "" };

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.repoNames).mockResolvedValue(["api", "web", "docs"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feat/login", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockResolvedValue(job);
});

const withSource = (dialog: React.ReactNode) => render(<PlacementsContext.Provider value={[source]}>{dialog}</PlacementsContext.Provider>);

it("starts a temporary overlay from what a source picks", async () => {
  const user = userEvent.setup();
  withSource(<TemporaryOverlayDialog open onOpenChange={vi.fn()} />);

  await user.click(await screen.findByRole("button", { name: "Branch set…" }));
  await user.click(await screen.findByRole("button", { name: "Use feat/login" }));
  expect(screen.queryByRole("button", { name: "Use feat/login" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Start" }));

  expect(api.startTemporaryOverlay).toHaveBeenCalledWith("", picked.repos, {});
});

it("fills a new overlay's name and repos from a source, and Back leaves the form as it was", async () => {
  const user = userEvent.setup();
  vi.mocked(api.saveOverlay).mockResolvedValue("feat-login");
  withSource(<OverlayDialog trigger="New overlay" title="New overlay" onSaved={vi.fn()} />);
  await user.click(screen.getByRole("button", { name: "New overlay" }));

  await user.click(await screen.findByRole("button", { name: "Branch set…" }));
  await user.click(screen.getByRole("button", { name: "Back" }));
  expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("");

  await user.click(screen.getByRole("button", { name: "Branch set…" }));
  await user.click(await screen.findByRole("button", { name: "Use feat/login" }));
  expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("feat-login");
  expect(screen.getByRole("checkbox", { name: "web" }).getAttribute("aria-checked")).toBe("true");
  expect(screen.getByRole("checkbox", { name: "docs" }).getAttribute("aria-checked")).toBe("false");
  await user.click(screen.getByRole("button", { name: "Create overlay" }));

  expect(api.saveOverlay).toHaveBeenCalledWith("", "feat-login", picked.repos.map((r) => ({ ...r, pre: undefined, post: undefined })), {});
});

it("offers a source that names a method only to roles that may call it", async () => {
  const guarded = { ...source, method: "git.CreateBranchSet" };
  const render_ = () => render(<PlacementsContext.Provider value={[guarded]}><TemporaryOverlayDialog open onOpenChange={vi.fn()} /></PlacementsContext.Provider>);

  vi.mocked(can).mockImplementation((method) => method !== "git.CreateBranchSet");
  const { unmount } = render_();
  await screen.findByRole("button", { name: "Start" });
  expect(screen.queryByRole("button", { name: "Branch set…" })).toBeNull();
  unmount();

  vi.mocked(can).mockReturnValue(true);
  render_();
  expect(await screen.findByRole("button", { name: "Branch set…" })).toBeTruthy();
});

it("offers no sources when no plugin adds one", async () => {
  render(<TemporaryOverlayDialog open onOpenChange={vi.fn()} />);
  await screen.findByRole("button", { name: "Start" });
  expect(screen.queryByRole("group", { name: "Start from" })).toBeNull();
});
