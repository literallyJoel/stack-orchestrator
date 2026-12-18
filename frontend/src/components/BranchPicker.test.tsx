// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api, type Branch } from "@/lib/api";
import { BranchPicker } from "./BranchPicker";
import { asAdmin } from "@/test/permissions";

asAdmin();

vi.mock("@/lib/api", () => ({
  api: {
    repoBranches: vi.fn(),
    fetchRepo: vi.fn(),
    pruneWorktrees: vi.fn(),
  },
}));


const deleted: Branch = {
  name: "accounts_admin_integration",
  remote: false,
  updated: 1,
  checkedOutIn: [{ path: "/Users/joel/sr/.worktrees/admin-integration/accounts", branch: "x", missing: true, main: false, overlay: "admin-integration" }],
};

describe("BranchPicker stale worktrees", () => {

  it("flags a branch held by a deleted folder and prunes it on request", async () => {
    const user = userEvent.setup();
    vi.mocked(api.repoBranches).mockResolvedValue([deleted]);
    vi.mocked(api.pruneWorktrees).mockResolvedValue({ id: "prune-1" } as never);
    render(<BranchPicker repo="accounts" value="" onChange={vi.fn()} />);

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("accounts_admin_integration is held by a worktree whose folder was deleted");

    await user.click(screen.getByRole("button", { name: "Prune stale worktrees" }));
    expect(api.pruneWorktrees).toHaveBeenCalledWith("accounts");
    expect(await screen.findByRole("button", { name: "Pruning…" })).toBeTruthy();
  });

  it("explains why a locked, offline worktree holds the branch without offering to prune it", async () => {
    vi.mocked(api.repoBranches).mockResolvedValue([{ ...deleted, checkedOutIn: [{ ...deleted.checkedOutIn[0], locked: true }] }]);
    render(<BranchPicker repo="accounts" value="" onChange={vi.fn()} />);
    await userEvent.click(screen.getByRole("combobox", { name: "Branch for accounts" }));
    await screen.findByRole("option", { name: /folder missing, locked/i });
    expect(screen.queryByRole("button", { name: "Prune stale worktrees" })).toBeNull();
  });

  it("shows no warning when nothing is stale", async () => {
    vi.mocked(api.repoBranches).mockResolvedValue([{ ...deleted, checkedOutIn: [{ ...deleted.checkedOutIn[0], missing: false }] }]);
    render(
      <BranchPicker repo="accounts" value="" onChange={vi.fn()} />,
    );
    await userEvent.click(screen.getByRole("combobox", { name: "Branch for accounts" }));
    await screen.findByRole("option", { name: /accounts_admin_integration/ });
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
