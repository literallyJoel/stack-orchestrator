// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { RemovalMode, type WorktreeRemoval } from "@/lib/api";
import { WorktreeRemovalDialog } from "./WorktreeRemovalDialog";

const dirty: WorktreeRemoval = {
  repo: "example",
  path: "/workspace/linked",
  modified: ["tracked.txt"],
  untracked: ["local.txt"],
  canStash: true,
  reviewId: "review-1",
};

it("shows dirty files and requires a separate discard confirmation", async () => {
  const user = userEvent.setup();
  const remove = vi.fn().mockResolvedValue({ id: "remove-1" });
  render(<WorktreeRemovalDialog label="Delete" title="Remove worktree?" load={async () => [dirty]} remove={remove} />);

  await user.click(screen.getByRole("button", { name: "Delete" }));
  await user.click(await screen.findByText("1 modified · 1 untracked"));
  expect(screen.getByText("tracked.txt")).toBeTruthy();
  expect(screen.getByText("local.txt")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Stash and remove" })).toBeTruthy();

  await user.click(screen.getByRole("button", { name: "Discard files…" }));
  expect(remove).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Discard and remove" }));
  expect(remove).toHaveBeenCalledWith(RemovalMode.DiscardAndRemove, { "/workspace/linked": "review-1" });
});
