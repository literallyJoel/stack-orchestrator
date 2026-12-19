// @vitest-environment jsdom
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { pluginApi } from "@/lib/api";
import { PluginDialogs } from "@/plugins/dialogs";
import { CallError, ConfirmButton, call, can, openDialog } from "./index";

vi.mock("@/lib/api", () => ({ api: {}, pluginApi: { call: vi.fn() } }));

it.each([
  [null, "The request failed."],
  [{ message: "Disconnected" }, "Disconnected"],
  ["Server stopped", "Server stopped"],
])("preserves a failed transport call as a CallError for %j", async (failure, message) => {
  vi.mocked(pluginApi.call).mockRejectedValueOnce(failure);
  await expect(call("hello.Greet")).rejects.toMatchObject({ name: "CallError", code: 1, message });
});

it("passes on the server's error code and data when a call fails", async () => {
  const notRunning = Object.assign(new Error("hello is not running"), {
    cause: { code: 2, message: "hello is not running", data: { plugin: "hello", state: "crashed" } },
  });
  vi.mocked(pluginApi.call).mockRejectedValue(notRunning);

  const error = await call("hello.Greet", "world").catch((e: unknown) => e);
  expect(pluginApi.call).toHaveBeenCalledWith("hello.Greet", ["world"]);
  expect(error).toBeInstanceOf(CallError);
  expect(error).toMatchObject({ message: "hello is not running", code: 2, data: { plugin: "hello", state: "crashed" } });
});

it("draws a plugin's dialog in its plugin's container and resolves with its result", async () => {
  render(<PluginDialogs />);
  // Stands in for a chunk the app serves at the hello plugin's URL.
  const openFromHello = new Function(
    "openDialog",
    "render",
    'return openDialog(render, { title: "Rename" });\n//# sourceURL=http://wails.localhost/plugins/hello/0.1.0/Badge.js',
  ) as (open: typeof openDialog, render: Parameters<typeof openDialog<string>>[0]) => Promise<string | undefined>;
  const result = openFromHello(openDialog, (close) => <button type="button" onClick={() => close("renamed")}>Save</button>);

  const save = await screen.findByRole("button", { name: "Save" });
  expect(screen.getByText("Rename")).toBeTruthy();
  expect(save.closest("[data-plugin]")?.getAttribute("data-plugin")).toBe("hello");
  await userEvent.click(save);
  expect(await result).toBe("renamed");
  expect(screen.queryByText("Rename")).toBeNull();
});

it("allows calls immediately on desktop and waits for permissions on web", () => {
  expect(can("hello.Greet")).toBe(import.meta.env.MODE !== "web");
});

it("runs a confirm button's action only after its dialog is accepted", async () => {
  const onConfirm = vi.fn();
  render(
    <>
      <PluginDialogs />
      <ConfirmButton label="Forget" title="Forget sign-in?" confirmLabel="Yes, forget" onConfirm={onConfirm} />
    </>,
  );

  await userEvent.click(screen.getByRole("button", { name: "Forget" }));
  await userEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByText("Forget sign-in?")).toBeNull());
  expect(onConfirm).not.toHaveBeenCalled();

  await userEvent.click(screen.getByRole("button", { name: "Forget" }));
  await userEvent.click(await screen.findByRole("button", { name: "Yes, forget" }));
  await waitFor(() => expect(onConfirm).toHaveBeenCalledOnce());
});
