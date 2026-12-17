// @vitest-environment jsdom
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import { promptApi, type Prompt } from "@/lib/api";
import { emit } from "@/test/events";
import { Prompts } from "./Prompts";

vi.mock("@/lib/host", async () => ({ ...await import("@/test/events"), kind: "desktop" }));
vi.mock("@/lib/api", () => ({ promptApi: { pending: vi.fn(), answer: vi.fn(), cancel: vi.fn() } }));

const passphrase: Prompt = { id: "p", plugin: "", kind: "secret", title: "SSH authentication", message: "Enter passphrase for key" };

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(promptApi.pending).mockResolvedValue([]);
  vi.mocked(promptApi.answer).mockResolvedValue(undefined);
  vi.mocked(promptApi.cancel).mockResolvedValue(undefined);
});

test("answers a secret prompt from a password field, then clears it", async () => {
  const user = userEvent.setup();
  render(<Prompts />);
  act(() => emit("prompts:changed", [passphrase]));
  const password = screen.getByLabelText("SSH authentication", { selector: "input" });
  expect(password.getAttribute("type")).toBe("password");
  expect(screen.getByText("Enter passphrase for key")).toBeTruthy();
  await user.type(password, "test secret");
  await user.click(screen.getByRole("button", { name: "Continue" }));
  expect(promptApi.answer).toHaveBeenCalledWith("p", "test secret");
  expect((password as HTMLInputElement).value).toBe("");
  act(() => emit("prompts:changed", []));
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("shows the oldest prompt first, names the plugin that asked, and trusts a host key with yes", async () => {
  const user = userEvent.setup();
  const hostKey: Prompt = { id: "k", plugin: "SSH", kind: "hostKey", title: "New host", message: "Are you sure you want to continue connecting?" };
  vi.mocked(promptApi.pending).mockResolvedValue([hostKey, passphrase]);
  render(<Prompts />);
  expect(await screen.findByText("Asked by SSH")).toBeTruthy();
  expect(screen.queryByRole("textbox")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Trust host" }));
  expect(promptApi.answer).toHaveBeenCalledWith("k", "yes");
});

test("cancelling a prompt answers nothing", async () => {
  const user = userEvent.setup();
  render(<Prompts />);
  act(() => emit("prompts:changed", [{ ...passphrase, kind: "text" }]));
  expect(screen.getByLabelText("SSH authentication", { selector: "input" }).getAttribute("type")).toBe("text");
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  expect(promptApi.cancel).toHaveBeenCalledWith("p");
  expect(promptApi.answer).not.toHaveBeenCalled();
});
