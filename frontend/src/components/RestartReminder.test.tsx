// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { RestartsProvider, useRestarts } from "@/lib/restarts";
import { clientPluginApi, pluginApi } from "@/lib/api";
import { RestartReminder } from "./RestartReminder";

vi.mock("@/lib/api", () => ({
  pluginApi: { restart: vi.fn() },
  clientPluginApi: { restart: vi.fn() },
}));

function Save() {
  const { add } = useRestarts();
  const save = () => {
    add({ kind: "plugin", group: "server", plugin: "example", name: "Example" });
    add({ kind: "plugin", group: "client", plugin: "example", name: "Example" });
  };
  return <button onClick={save}>Save</button>;
}

it("retries only the failed half of a two-part plugin, even after a reload", async () => {
  localStorage.clear();
  const user = userEvent.setup();
  vi.mocked(pluginApi.restart).mockResolvedValue();
  vi.mocked(clientPluginApi.restart).mockRejectedValueOnce(new Error("busy")).mockResolvedValue();
  const view = <RestartsProvider><Save /><RestartReminder /></RestartsProvider>;
  const { unmount } = render(view);
  await user.click(screen.getByText("Save"));
  await user.click(screen.getByRole("button", { name: "Restart" }));
  expect((await screen.findByRole("alert")).textContent).toContain("busy");
  unmount();
  render(view);
  await user.click(screen.getByRole("button", { name: "Restart" }));
  expect(pluginApi.restart).toHaveBeenCalledTimes(1);
  expect(clientPluginApi.restart).toHaveBeenCalledTimes(2);
  expect(screen.queryByText("Restart to apply")).toBeNull();
});
