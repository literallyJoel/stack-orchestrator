// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api, RemovalMode } from "@/lib/api";
import { asAdmin } from "@/test/permissions";
import { EndTemporaryOverlayButton, TemporaryOverlayDialog } from "./TemporaryOverlay";

asAdmin();

vi.mock("@/lib/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api")>()),
  api: {
    repoNames: vi.fn(), repoBranches: vi.fn(), fetchRepo: vi.fn(), pruneWorktrees: vi.fn(),
    startTemporaryOverlay: vi.fn(), previewTemporaryEnd: vi.fn(), endTemporaryOverlay: vi.fn(), saveOverlay: vi.fn(),
  },
}));

const job = { id: "j1", status: "running" as const, title: "temporary overlay", startedAt: "", endedAt: "" };

async function pickBranch(user: ReturnType<typeof userEvent.setup>, repo: string, label = "Repo") {
  await user.selectOptions(await screen.findByRole("combobox", { name: label }), repo);
  await user.click(screen.getByRole("combobox", { name: `Branch for ${repo}` }));
  await user.click(await screen.findByRole("option", { name: /feature\/a/ }));
}

it("starts a temporary overlay from one repo and branch", async () => {
  const user = userEvent.setup();
  const onOpenChange = vi.fn();
  vi.mocked(api.repoNames).mockResolvedValue(["alpha", "beta"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feature/a", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockResolvedValue(job);
  render(<TemporaryOverlayDialog open onOpenChange={onOpenChange} />);

  const start = await screen.findByRole("button", { name: "Start" });
  expect((start as HTMLButtonElement).disabled).toBe(true);
  await pickBranch(user, "alpha");
  await user.click(screen.getByRole("button", { name: "Start" }));

  expect(api.startTemporaryOverlay).toHaveBeenCalledWith("", [{ repo: "alpha", branch: "feature/a" }], {});
  expect(onOpenChange).toHaveBeenCalledWith(false);
});

it("adds another repo, which cannot repeat the first", async () => {
  const user = userEvent.setup();
  vi.mocked(api.repoNames).mockResolvedValue(["alpha", "beta"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feature/a", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockClear().mockResolvedValue(job);
  render(<TemporaryOverlayDialog open onOpenChange={vi.fn()} />);

  await pickBranch(user, "alpha");
  await user.click(screen.getByRole("button", { name: "Add another repo" }));
  const second = await screen.findByRole("combobox", { name: "Repo 2" });
  expect(within(second).queryByRole("option", { name: "alpha" })).toBeNull();
  await pickBranch(user, "beta", "Repo 2");
  await user.click(screen.getByRole("button", { name: "Start" }));
  expect(api.startTemporaryOverlay).toHaveBeenCalledWith("", [
    { repo: "alpha", branch: "feature/a" }, { repo: "beta", branch: "feature/a" },
  ], {});
});

it("opens the full editor with the choices so far, temporary behaviour on", async () => {
  const user = userEvent.setup();
  const onOpenChange = vi.fn();
  vi.mocked(api.repoNames).mockResolvedValue(["alpha", "beta"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feature/a", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockClear().mockResolvedValue(job);
  render(<TemporaryOverlayDialog open onOpenChange={onOpenChange} />);

  await pickBranch(user, "alpha");
  await user.click(screen.getByRole("button", { name: "More options…" }));
  expect(onOpenChange).toHaveBeenCalledWith(false);
  const editor = await screen.findByRole("button", { name: "Start temporary overlay" });
  expect((await screen.findByRole("checkbox", { name: "alpha" })).getAttribute("aria-checked")).toBe("true");
  expect((screen.getByRole("switch") as HTMLElement).getAttribute("aria-checked")).toBe("true");
  await user.click(editor);
  expect(api.startTemporaryOverlay).toHaveBeenCalledWith("", [{ repo: "alpha", branch: "feature/a" }], {});
});

it("shows why a temporary overlay could not start and stays open", async () => {
  const user = userEvent.setup();
  const onOpenChange = vi.fn();
  vi.mocked(api.repoNames).mockResolvedValue(["alpha"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feature/a", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockRejectedValue(new Error("alpha has no branch feature/a"));
  render(<TemporaryOverlayDialog open onOpenChange={onOpenChange} />);

  await pickBranch(user, "alpha");
  await user.click(screen.getByRole("button", { name: "Start" }));
  expect((await screen.findByRole("alert")).textContent).toContain("alpha has no branch feature/a");
  expect(onOpenChange).not.toHaveBeenCalledWith(false);
});

it("ends a clean temporary overlay with one confirmation", async () => {
  const user = userEvent.setup();
  vi.mocked(api.previewTemporaryEnd).mockResolvedValue([
    { repo: "alpha", path: "/w/.worktrees/q/alpha", modified: [], untracked: [], canStash: true, reviewId: "r" },
  ]);
  vi.mocked(api.endTemporaryOverlay).mockResolvedValue(job);
  render(<EndTemporaryOverlayButton id="temp-feature-a" returnTo="login" active />);

  await user.click(screen.getByRole("button", { name: "End temporary overlay" }));
  expect(await screen.findByText(/Goes back to login/)).toBeTruthy();
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "End temporary overlay" }));
  expect(api.endTemporaryOverlay).toHaveBeenCalledWith("temp-feature-a", RemovalMode.RemoveClean, { "/w/.worktrees/q/alpha": "r" });
});

it("can end a temporary overlay even when its worktrees are already gone", async () => {
  const user = userEvent.setup();
  vi.mocked(api.previewTemporaryEnd).mockResolvedValue([]);
  vi.mocked(api.endTemporaryOverlay).mockResolvedValue(job);
  render(<EndTemporaryOverlayButton id="leftover" returnTo="" active={false} />);
  await user.click(screen.getByRole("button", { name: "End temporary overlay" }));
  await screen.findByText("There are no worktrees on disk.");
  await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "End temporary overlay" }));
  expect(api.endTemporaryOverlay).toHaveBeenCalledWith("leftover", RemovalMode.RemoveClean, {});
});

it("asks before discarding local changes when ending", async () => {
  const user = userEvent.setup();
  vi.mocked(api.endTemporaryOverlay).mockClear();
  vi.mocked(api.previewTemporaryEnd).mockResolvedValue([
    { repo: "alpha", path: "/w/.worktrees/q/alpha", modified: ["a.ts"], untracked: [], canStash: true, reviewId: "r" },
  ]);
  render(<EndTemporaryOverlayButton id="q" returnTo="" active />);
  await user.click(screen.getByRole("button", { name: "End temporary overlay" }));
  expect(await screen.findByRole("button", { name: "Stash and remove" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Discard files…" })).toBeTruthy();
  expect(api.endTemporaryOverlay).not.toHaveBeenCalled();
});

it("starts afresh each time it opens", async () => {
  const user = userEvent.setup();
  vi.mocked(api.repoNames).mockResolvedValue(["alpha", "beta"]);
  vi.mocked(api.repoBranches).mockResolvedValue([{ name: "feature/a", remote: false, updated: 1, checkedOutIn: [] }]);
  vi.mocked(api.startTemporaryOverlay).mockReset().mockRejectedValue(new Error("alpha is busy"));
  const { rerender } = render(<TemporaryOverlayDialog open onOpenChange={vi.fn()} />);
  await pickBranch(user, "alpha");
  await user.click(screen.getByRole("button", { name: "Start" }));
  await screen.findByText(/alpha is busy/);

  rerender(<TemporaryOverlayDialog open={false} onOpenChange={vi.fn()} />);
  rerender(<TemporaryOverlayDialog open onOpenChange={vi.fn()} />);
  expect(((await screen.findByRole("combobox", { name: "Repo" })) as HTMLSelectElement).value).toBe("");
  expect(screen.queryByText(/alpha is busy/)).toBeNull();
});
