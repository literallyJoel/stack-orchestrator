// @vitest-environment jsdom
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  api: { stackGates: vi.fn(), setGateOrder: vi.fn() },
}));

import { api, type Stack } from "@/lib/api";
import { GateOrder } from "./GateOrder";

const stack = (gateOrder?: Record<string, string[]>): Stack => ({
  id: "dev", name: "Dev", composeFiles: [], projectName: "dev", profiles: [], serviceRepos: {}, gateOrder,
});

const gates = [{
  point: "swap.beforeSwitch",
  gates: [{ plugin: "migrations", name: "Migrations" }, { plugin: "checks", name: "Checks" }],
}];

describe("GateOrder", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(api.setGateOrder).mockResolvedValue();
  });

  it("shows nothing while no plugin has gates", async () => {
    vi.mocked(api.stackGates).mockResolvedValue([]);
    await act(async () => { render(<GateOrder stack={stack()} onChanged={() => {}} />); });
    expect(screen.queryByRole("button", { name: "Gates" })).toBeNull();
  });

  it("ignores a slow reply from the previous stack", async () => {
    let fail!: (reason: Error) => void;
    vi.mocked(api.stackGates)
      .mockImplementationOnce(() => new Promise((_, reject) => { fail = reject; }))
      .mockResolvedValueOnce(gates);
    const { rerender } = render(<GateOrder stack={{ ...stack(), id: "old" }} onChanged={() => {}} />);
    rerender(<GateOrder stack={stack()} onChanged={() => {}} />);
    await screen.findByRole("button", { name: "Gates" });
    await act(async () => { fail(new Error("old stack unavailable")); });
    expect(screen.getByRole("button", { name: "Gates" })).toBeTruthy();
  });

  it("shows the order the gates run in and saves a change to it", async () => {
    vi.mocked(api.stackGates).mockResolvedValue(gates);
    const onChanged = vi.fn();
    render(<GateOrder stack={stack()} onChanged={onChanged} />);
    await userEvent.click(await screen.findByRole("button", { name: "Gates" }));

    expect(screen.getAllByRole("listitem").map((item) => item.textContent)).toEqual(["Migrations", "Checks"]);
    expect(screen.queryByRole("button", { name: "Use the plugins’ order" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Run Checks earlier" }));
    expect(api.setGateOrder).toHaveBeenCalledWith("dev", "swap.beforeSwitch", ["checks", "migrations"]);
    expect(onChanged).toHaveBeenCalled();
  });

  it("goes back to the plugins' order", async () => {
    vi.mocked(api.stackGates).mockResolvedValue(gates);
    render(<GateOrder stack={stack({ "swap.beforeSwitch": ["migrations", "checks"] })} onChanged={() => {}} />);
    await userEvent.click(await screen.findByRole("button", { name: "Gates" }));

    await userEvent.click(screen.getByRole("button", { name: "Use the plugins’ order" }));
    expect(api.setGateOrder).toHaveBeenCalledWith("dev", "swap.beforeSwitch", []);
  });
});
