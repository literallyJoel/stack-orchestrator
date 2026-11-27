// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ConfirmButton } from "./ConfirmButton";

describe("ConfirmButton", () => {
  it("runs the action only after confirmation", async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    render(
      <ConfirmButton
        label="Teardown"
        title="Remove worktrees?"
        description="Branches are kept."
        confirmLabel="Remove"
        confirmVariant="destructive"
        onConfirm={onConfirm}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Teardown" }));
    expect(await screen.findByText("Remove worktrees?")).toBeTruthy();
    expect(onConfirm).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Remove" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("does not run the action when cancelled", async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    render(
      <ConfirmButton label="Down" title="Stop?" description="Stops containers." confirmLabel="Stop" onConfirm={onConfirm} />,
    );

    await user.click(screen.getByRole("button", { name: "Down" }));
    await user.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(onConfirm).not.toHaveBeenCalled();
  });
});
