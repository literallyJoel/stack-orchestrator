// @vitest-environment jsdom
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { deferred } from "@/test/events";
import ProvidersCard from "../../../plugins/handoff/ui/src/ProvidersCard.jsx";

const call = vi.hoisted(() => vi.fn());
vi.mock("@stack-orchestrator/ui-sdk", async () => ({
  ...(await import("@/plugins/parts")),
  call,
  can: () => true,
  useJobs: () => [],
}));

it("saves models together, preserving unavailable providers and the draft after a failed save", async () => {
  const user = userEvent.setup();
  const settings = { defaultProvider: "t3", backupProviders: ["offline"], runtimeMode: "auto", cliModels: {} };
  const refresh = deferred<typeof settings>();
  const save = vi.fn().mockRejectedValueOnce(new Error("Write failed")).mockResolvedValue(undefined);
  call.mockImplementation(async (method, args) => {
    if (method === "agents.Models") return ["first", "second"];
    if (method === "handoff.SetSettings") return save(args);
    if (method !== "handoff.Overview") throw new Error(method);
    return {
      settings: save.mock.calls.length ? await refresh.promise : settings,
      maxBackups: 2, default: "t3", modes: [{ value: "auto", label: "Auto" }],
      providers: [{ id: "codex", name: "Codex", ready: true }],
    };
  });
  render(<ProvidersCard />);
  for (const id of ["t3", "offline"]) {
    const option = await screen.findByRole("option", { name: id + " (unavailable)", selected: true });
    expect(option.getAttribute("value")).toBe(id);
  }
  await user.type(screen.getByLabelText("Model"), "first");
  await user.tab();
  expect(document.activeElement).toBe(screen.getByLabelText("Backup 1"));
  await user.keyboard("second");
  await user.tab();
  expect(save).not.toHaveBeenCalled();

  const submit = screen.getByRole("button", { name: "Save models" });
  await user.click(submit);
  await screen.findByText("Write failed");
  expect(screen.getByDisplayValue("second")).toBeTruthy();
  await user.click(submit);
  await screen.findByText("Refreshing providers…");
  expect(screen.getByDisplayValue("second")).toBeTruthy();
  const saved = { ...settings, cliModels: { codex: { model: "first", backups: ["second"] } } };
  expect(save).toHaveBeenLastCalledWith(expect.objectContaining({
    ...settings, cliModels: { codex: { model: "first", backups: expect.arrayContaining(["second"]) } },
  }));
  refresh.resolve(saved);
  await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  await user.clear(screen.getByLabelText("Model"));
  await user.click(screen.getByRole("button", { name: "Discard" }));
  expect(screen.getByDisplayValue("first")).toBeTruthy();
  expect(save).toHaveBeenCalledTimes(2);
});
