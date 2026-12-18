// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/api", () => ({
  api: { unavailableStrategies: vi.fn(), stackUp: vi.fn(), stackUpWithRecreate: vi.fn() },
}));

import { api, type Stack } from "@/lib/api";
import { StartButton } from "./StartButton";

const stack = (strategies?: Record<string, string>): Stack => ({
  id: "dev", name: "Dev", composeFiles: [], projectName: "dev", profiles: [], serviceRepos: {}, strategies,
});

describe("StartButton", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(api.stackUp).mockResolvedValue({} as never);
    vi.mocked(api.stackUpWithRecreate).mockResolvedValue({} as never);
  });

  it("starts a stack without strategies at once", async () => {
    render(<StartButton stack={stack()} />);
    await userEvent.click(screen.getByRole("button", { name: "Start" }));
    expect(api.unavailableStrategies).not.toHaveBeenCalled();
    expect(api.stackUp).toHaveBeenCalledWith("dev");
  });

  it("asks before recreating a service whose strategy can't run", async () => {
    vi.mocked(api.unavailableStrategies).mockResolvedValue({ web: "web's swap strategy, from the deploy plugin, is not running" });
    render(<StartButton stack={stack({ web: "deploy" })} />);
    await userEvent.click(screen.getByRole("button", { name: "Start" }));

    expect(await screen.findByText(/^Web's swap strategy, from the deploy plugin, is not running\./)).toBeTruthy();
    expect(api.stackUp).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Use recreate" }));
    expect(api.stackUpWithRecreate).toHaveBeenCalledWith("dev");
  });

  it("starts as usual when every strategy can run", async () => {
    vi.mocked(api.unavailableStrategies).mockResolvedValue({});
    render(<StartButton stack={stack({ web: "deploy" })} />);
    await userEvent.click(screen.getByRole("button", { name: "Start" }));
    await vi.waitFor(() => expect(api.stackUp).toHaveBeenCalledWith("dev"));
  });
});
