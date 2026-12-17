// @vitest-environment jsdom
import { expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { api } from "@/lib/api";
import { CheckSettings } from "./CheckSettings";

vi.mock("@/lib/api", () => ({ api: { editChecks: vi.fn() } }));

it("keeps a draft tied to the commands the user saw when opening the editor", async () => {
  const user = userEvent.setup();
  const stack = { id: "dev", name: "Dev", projectName: "dev", composeFiles: [], profiles: [], serviceRepos: {} };
  const check = { id: "ready", name: "Ready", run: "test -e ready" };
  const newer = { ...check, run: "test -s ready" };
  vi.mocked(api.editChecks).mockRejectedValueOnce(new Error("Checks changed"));
  const view = render(<CheckSettings stack={{ ...stack, checks: [check] }} />);
  const open = () => user.click(screen.getByRole("button", { name: "Configure checks" }));
  await open();
  await user.type(screen.getByLabelText("Guidance if the check fails"), "Prepare settings");
  view.rerender(<CheckSettings stack={{ ...stack, checks: [newer] }} />);
  await user.click(screen.getByRole("button", { name: "Save checks" }));
  expect(api.editChecks).toHaveBeenCalledWith("dev", [check], [{ ...check, hint: "Prepare settings" }]);
  expect((await screen.findByRole("alert")).textContent).toContain("Checks changed");
  expect(screen.getByDisplayValue("Prepare settings")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  await open();
  expect(screen.getByDisplayValue(newer.run)).toBeTruthy();
});
