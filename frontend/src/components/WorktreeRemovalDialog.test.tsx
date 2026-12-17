// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { RemovalMode, type WorktreeRemoval } from "@/lib/api";
import { ActionsContext, useActions } from "@/lib/actions";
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

it("refreshes the preview after a refusal before a removal job starts", async () => {
  const user = userEvent.setup();
  let files: WorktreeRemoval = { ...dirty, modified: [], untracked: [], reviewId: "clean" };
  const remove = vi.fn().mockRejectedValueOnce(new Error("Files changed")).mockResolvedValue({ id: "retry" });
  render(<WorktreeRemovalDialog label="Delete" title="Remove?" load={async () => [files]} remove={remove} />);

  await user.click(screen.getByRole("button", { name: "Delete" }));
  await screen.findByText("Clean");
  files = dirty;
  await user.click(screen.getByRole("button", { name: "Remove" }));
  expect(await screen.findByText("Files changed")).toBeTruthy();
  await screen.findByText("1 modified · 1 untracked");
  expect(screen.queryByText("Clean")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Recheck files" }));
  expect(screen.queryByText("Files changed")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Stash and remove" }));
  expect(remove).toHaveBeenLastCalledWith(RemovalMode.StashAndRemove, { [dirty.path]: dirty.reviewId });
});

it("requires fresh confirmation when a background refresh changes the files under review", async () => {
  const user = userEvent.setup();
  const remove = vi.fn();
  function Review({ refreshKey }: { refreshKey: number }) {
    const actions = useActions();
    const load = async () => [refreshKey ? { ...dirty, untracked: ["new.txt", "local.txt"], reviewId: "new" } : dirty];
    return (
      <ActionsContext.Provider value={{ ...actions, refreshKey }}>
        <WorktreeRemovalDialog label="Delete" title="Remove?" load={load} remove={remove} />
      </ActionsContext.Provider>
    );
  }
  const { rerender } = render(<Review refreshKey={0} />);
  await user.click(screen.getByRole("button", { name: "Delete" }));
  await user.click(await screen.findByRole("button", { name: "Discard files…" }));
  expect(screen.getByRole("button", { name: "Discard and remove" })).toBeTruthy();
  rerender(<Review refreshKey={1} />);
  await screen.findByText("1 modified · 2 untracked");
  expect(screen.queryByRole("button", { name: "Discard and remove" })).toBeNull();
  expect(screen.getByRole("button", { name: "Discard files…" })).toBeTruthy();
  expect(remove).not.toHaveBeenCalled();
});
