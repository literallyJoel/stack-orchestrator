// @vitest-environment jsdom
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  api: { stackStrategies: vi.fn(), setStrategy: vi.fn(), setStrategyFallback: vi.fn() },
}));

import { api, type Stack } from "@/lib/api";
import { StrategyPicker } from "./StrategyPicker";

const stack: Stack = { id: "dev", name: "Dev", composeFiles: [], projectName: "dev", profiles: [], serviceRepos: {} };
const blueGreen = (missing: string[]) => ({ plugin: "deploy", name: "Blue-green", missing });

describe("StrategyPicker", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(api.setStrategy).mockResolvedValue();
    vi.mocked(api.setStrategyFallback).mockResolvedValue();
  });

  it("shows nothing while no strategy is running or picked", async () => {
    vi.mocked(api.stackStrategies).mockResolvedValue({ fallback: false, services: [{ service: "web", plugin: "", choices: [] }] });
    await act(async () => { render(<StrategyPicker stack={stack} onChanged={() => {}} />); });
    expect(screen.queryByRole("button", { name: "Strategies" })).toBeNull();
  });

  it("refreshes service choices when the same stack changes Compose files", async () => {
    const original = { ...stack, composeFiles: ["web.yml"], strategies: { web: "deploy" } };
    const web = { service: "web", plugin: "deploy", choices: [blueGreen([])] };
    const apiService = { ...web, service: "api", plugin: "" };
    vi.mocked(api.stackStrategies)
      .mockResolvedValueOnce({ fallback: false, services: [web] })
      .mockResolvedValueOnce({ fallback: false, services: [web, apiService] });
    const { rerender } = render(<StrategyPicker stack={original} onChanged={() => {}} />);
    await userEvent.click(await screen.findByRole("button", { name: "Strategies" }));
    expect(screen.queryByLabelText("api")).toBeNull();

    const edited = { ...original, composeFiles: ["web.yml", "api.yml"] };
    rerender(<StrategyPicker stack={edited} onChanged={() => {}} />);
    await screen.findByLabelText("api");
  });

  it("ignores a slow reply from the previous stack", async () => {
    let fail!: (reason: Error) => void;
    vi.mocked(api.stackStrategies)
      .mockImplementationOnce(() => new Promise((_, reject) => { fail = reject; }))
      .mockResolvedValueOnce({ fallback: false, services: [{ service: "web", plugin: "", choices: [blueGreen([])] }] });
    const { rerender } = render(<StrategyPicker stack={{ ...stack, id: "old" }} onChanged={() => {}} />);
    rerender(<StrategyPicker stack={stack} onChanged={() => {}} />);
    await screen.findByRole("button", { name: "Strategies" });
    await act(async () => { fail(new Error("old stack unavailable")); });
    expect(screen.getByRole("button", { name: "Strategies" })).toBeTruthy();
  });

  it("offers a strategy only to the services that meet its requirements", async () => {
    vi.mocked(api.stackStrategies).mockResolvedValue({
      fallback: false,
      services: [
        { service: "db", plugin: "", choices: [blueGreen(["a health check", "the label traefik.enable"])] },
        { service: "web", plugin: "", choices: [blueGreen([])] },
      ],
    });
    const onChanged = vi.fn();
    render(<StrategyPicker stack={stack} onChanged={onChanged} />);
    await userEvent.click(await screen.findByRole("button", { name: "Strategies" }));

    const db = screen.getByRole("combobox", { name: "db", description: "Blue-green needs a health check and the label traefik.enable." });
    expect(within(db).getByRole<HTMLOptionElement>("option", { name: "Blue-green" }).disabled).toBe(true);
    await userEvent.selectOptions(screen.getByLabelText("web"), "Blue-green");
    expect(api.setStrategy).toHaveBeenCalledWith("dev", "web", "deploy");
    expect(onChanged).toHaveBeenCalled();
  });

  it("says why a picked strategy can't run and sets the fallback", async () => {
    vi.mocked(api.stackStrategies).mockResolvedValue({
      fallback: false,
      services: [{ service: "web", plugin: "deploy", unavailable: "web's swap strategy, from the deploy plugin, is not running", choices: [] }],
    });
    render(<StrategyPicker stack={stack} onChanged={() => {}} />);
    await userEvent.click(await screen.findByRole("button", { name: "Strategies" }));

    expect(screen.getByText("web's swap strategy, from the deploy plugin, is not running.")).toBeTruthy();
    expect(screen.getByLabelText<HTMLSelectElement>("web").value).toBe("deploy");
    await userEvent.click(screen.getByRole("checkbox"));
    expect(api.setStrategyFallback).toHaveBeenCalledWith("dev", true);
  });
});
