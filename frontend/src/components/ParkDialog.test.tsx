// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { api } from "@/lib/api";
import { ParkDialog, parkable } from "./ParkDialog";

vi.mock("@/lib/api", () => ({ api: { parkInOverlay: vi.fn() } }));

const base = { path: "", changed: 0, ahead: 0, behind: 0, onDefault: false, overlay: "" };

it("offers only main checkouts on another branch and parks the chosen repos", async () => {
  vi.mocked(api.parkInOverlay).mockResolvedValue({ id: "j", status: "running", title: "park", startedAt: "", endedAt: "" });
  const checkouts = parkable([
    { ...base, repo: "api", branch: "feat/billing", changed: 2 },
    { ...base, repo: "db", branch: "main", onDefault: true },
    { ...base, repo: "web", branch: "feat/billing-ui" },
    { ...base, repo: "worker", branch: "feat/x", overlay: "other" },
  ]);
  expect(checkouts.map(({ repo }) => repo)).toEqual(["api", "web"]);
  render(<ParkDialog checkouts={checkouts} />);
  await userEvent.click(screen.getByRole("button", { name: "Park in overlay" }));
  expect((screen.getByLabelText("Overlay name") as HTMLInputElement).value).toBe("feat/billing");
  await userEvent.click(screen.getAllByRole("checkbox")[1]);
  await userEvent.clear(screen.getByLabelText("Overlay name"));
  await userEvent.type(screen.getByLabelText("Overlay name"), "Billing");
  await userEvent.click(screen.getByRole("button", { name: "Park" }));
  expect(api.parkInOverlay).toHaveBeenCalledWith("Billing", ["api"]);
});
