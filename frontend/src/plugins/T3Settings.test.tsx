// @vitest-environment jsdom
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { deferred, emit } from "@/test/events";
import { ConnectionCard } from "../../../plugins/t3/ui/src/ConnectionCard.jsx";

// The SDK is the boundary: the plugin's methods and events are played here.
const sdk = vi.hoisted(() => ({
  can: vi.fn((_method: string) => true),
  call: vi.fn(),
  cancelJob: vi.fn(),
  useJob: vi.fn(() => ({ job: undefined, lines: [] as string[] })),
  useFeature: vi.fn((_id: string) => true),
  host: { copyText: vi.fn() },
  openDialog: vi.fn(),
}));
// The shared parts are the SDK's own; their dialogs open through the mocked openDialog.
vi.mock("@/plugins/dialogs", () => ({ openDialog: sdk.openDialog }));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const events = await import("@/test/events");
  return { ...sdk, ...(await import("@/plugins/parts")), onEvent: (name: string, fn: (data: unknown) => void) => events.onEvent(name, (event) => fn(event.data)) };
});

const prefs = { baseUrl: "http://127.0.0.1:3773", providerInstanceId: "", model: "", backupModels: [] };

function status(overrides: object) {
  return {
    installed: true, cliFound: true, connected: false, hasSignIn: false, expired: false, ceiling: "",
    ceilingLabel: "", maxBackups: 2, limited: false, problem: "", preferences: prefs, ...overrides,
  };
}

/** Answers the plugin's methods; a method not listed is a test mistake. */
function plugin(methods: Record<string, (...args: unknown[]) => unknown>) {
  sdk.call.mockImplementation((method: string, ...args: unknown[]) => {
    if (!(method in methods)) throw new Error(`unexpected call ${method}`);
    return Promise.resolve(methods[method](...args));
  });
}

describe("T3 connection card", () => {
  beforeEach(() => { vi.clearAllMocks(); sdk.can.mockReturnValue(true); sdk.useFeature.mockReturnValue(true); });

  it("shows connection status without sign-in controls to a viewer", async () => {
    sdk.can.mockImplementation((method) => method === "t3.Status");
    plugin({ "t3.Status": () => status({}) });
    render(<ConnectionCard />);
    expect(await screen.findByText("T3 Code is disconnected")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("offers to connect when there is no sign-in", async () => {
    plugin({ "t3.Status": () => status({}) });
    render(<ConnectionCard />);
    expect(await screen.findByRole("button", { name: "Connect T3 Code" })).toBeTruthy();
    expect(screen.getByText(/Click Connect/)).toBeTruthy();
  });

  it("explains how to get a code when the T3 CLI is missing", async () => {
    plugin({ "t3.Status": () => status({ cliFound: false }) });
    render(<ConnectionCard />);
    expect(await screen.findByText(/Sharing & access/)).toBeTruthy();
    expect(screen.queryByText(/Copy the code/)).toBeNull();
  });

  it("can forget a saved sign-in even when the T3 server is offline", async () => {
    plugin({ "t3.Status": () => status({ installed: false, cliFound: false, hasSignIn: true }) });
    render(<ConnectionCard />);
    expect(await screen.findByRole("button", { name: "Forget sign-in" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Connect T3 Code" })).toBeNull();
  });

  it("takes the latest sign-in code from the event over a stale read", async () => {
    const pending = deferred<unknown>();
    plugin({
      "t3.Status": () => status({}),
      "t3.Connect": () => ({ id: "job-1" }),
    });
    const connect = sdk.call.getMockImplementation()!;
    sdk.call.mockImplementation((method: string, ...args: unknown[]) =>
      method === "t3.PendingCode" ? pending.promise : connect(method, ...args));
    render(<ConnectionCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Connect T3 Code" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("t3.PendingCode"));
    act(() => emit("t3.signin", { code: "LATEST", expiresAt: "", approvalUrl: "https://example.com" }));
    await act(async () => pending.resolve({ code: "", expiresAt: "", approvalUrl: "" }));
    expect(await screen.findByText("LATEST")).toBeTruthy();
  });

  it("shows the approved access level once connected", async () => {
    plugin({
      "t3.Status": () => status({ connected: true, ceiling: "auto", ceilingLabel: "Auto" }),
      "t3.Options": () => ({ projects: [], project: null, models: [], modes: [] }),
    });
    render(<ConnectionCard />);
    expect(await screen.findByText("Approved up to Auto")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeTruthy();
  });

  it("keeps a read-only connection manageable without offering unusable models", async () => {
    plugin({
      "t3.Status": () => status({ connected: true, hasSignIn: true, problem: "Read-only access. Reconnect to start threads" }),
    });
    render(<ConnectionCard />);
    expect(await screen.findByText(/Read-only access/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Disconnect" })).toBeTruthy();
    expect(screen.queryByLabelText("Default model")).toBeNull();
    expect(screen.queryByText(/Approved up to/)).toBeNull();
  });

  it("can discover newly enabled models without signing in again", async () => {
    let problem = "No models available";
    plugin({
      "t3.Status": () => status({ connected: true, ceiling: "auto", ceilingLabel: "Auto", problem }),
      "t3.Options": () => ({ models: [{ providerInstanceId: "a", model: "m", label: "Fast", providerName: "Example" }] }),
    });
    render(<ConnectionCard />);
    expect(await screen.findByText("No models available.")).toBeTruthy();
    expect(screen.queryByLabelText("Default model")).toBeNull();
    problem = "";
    await userEvent.click(screen.getByRole("button", { name: "Check for models" }));
    expect(await screen.findByLabelText("Default model")).toBeTruthy();
    expect(screen.queryByText("No models available.")).toBeNull();
  });

  it("holds preference edits until the saved settings have been read back", async () => {
    const first = status({ connected: true });
    const refreshed = deferred<unknown>();
    const model = { providerInstanceId: "p", model: "m" };
    const saved = vi.fn();
    plugin({
      "t3.Status": () => first,
      "t3.SetPreferences": saved,
      "t3.Options": () => ({ projects: [], project: null, models: [{ ...model, label: "Fast", providerName: "Example" }], modes: [] }),
    });
    const user = userEvent.setup();
    render(<ConnectionCard />);
    const primary = await screen.findByLabelText("Default model");
    await screen.findAllByRole("option", { name: "Fast (Example)" });
    // From here the status read after the save stays pending.
    const answer = sdk.call.getMockImplementation()!;
    sdk.call.mockImplementation((method: string, ...args: unknown[]) =>
      method === "t3.Status" ? refreshed.promise : answer(method, ...args));
    await user.selectOptions(primary, "p|m");
    const backup = screen.getByLabelText("Backup model 1");
    expect(backup.matches(":disabled")).toBe(true);
    await act(async () => refreshed.resolve({ ...first, preferences: { ...prefs, ...model } }));
    await user.selectOptions(backup, "p|m");
    expect(saved).toHaveBeenLastCalledWith({ ...prefs, ...model, backupModels: [model] });
  });

  it("leaves out the handoff models while the Handoff plugin is off", async () => {
    sdk.useFeature.mockImplementation((id) => id !== "handoffs");
    plugin({ "t3.Status": () => status({ connected: true, hasSignIn: true }) });
    render(<ConnectionCard />);
    expect(await screen.findByText("Handoffs to T3 threads need the Handoff plugin.")).toBeTruthy();
    expect(screen.queryByLabelText("Default model")).toBeNull();
  });

  it("offers to renew an expired sign-in", async () => {
    plugin({ "t3.Status": () => status({ expired: true, hasSignIn: true }) });
    render(<ConnectionCard />);
    expect(await screen.findByText(/has expired/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Renew sign-in" })).toBeTruthy();
  });
});
