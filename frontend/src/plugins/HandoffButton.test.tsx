// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { deferred } from "@/test/events";
import HandoffButton from "../../../plugins/handoff/ui/src/HandoffButton.jsx";

// The SDK is the boundary: the plugin's methods and the app's jobs are played here.
const sdk = vi.hoisted(() => ({
  can: vi.fn((_method: string) => true),
  call: vi.fn(),
  useJobs: vi.fn((): { id: string; status: string }[] => []),
  useWatchJob: () => sdk.watchJob,
  watchJob: vi.fn(),
  openDialog: vi.fn(),
}));
// The shared parts are the SDK's own; their dialogs open through the mocked openDialog.
vi.mock("@/plugins/dialogs", () => ({ openDialog: sdk.openDialog }));
vi.mock("@stack-orchestrator/ui-sdk", async () => ({ ...sdk, ...(await import("@/plugins/parts")) }));

const base = {
  name: "handoff-test",
  path: "/Users/me/sr/handoff-test",
  branch: "feature/x",
  ahead: 0,
  behind: 0,
  changed: 0,
  conflicted: 0,
};

const codexOnly = {
  settings: { defaultProvider: "", backupProviders: [], runtimeMode: "auto", cliModels: {} },
  providers: [{ id: "codex", name: "Codex", plugin: false, ready: true, note: "" }],
  default: "codex",
  maxBackups: 2,
  modes: [{ value: "auto", label: "Auto" }],
};

/** Answers handoff.Overview with overview and handoff.Start with start. */
function plugin(overview: object, start: () => Promise<unknown> = () => Promise.resolve({ id: "job-1" })) {
  sdk.call.mockImplementation((method: string) => {
    if (method === "handoff.Overview") return Promise.resolve(overview);
    if (method === "handoff.Start") return start();
    throw new Error(`unexpected call ${method}`);
  });
}

const started = () => sdk.call.mock.calls.find(([method]) => method === "handoff.Start")?.[1];

describe("HandoffButton", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sdk.useJobs.mockReset();
  });

  it("does not load or offer a handoff when the role cannot start one", () => {
    sdk.can.mockReturnValueOnce(false);
    plugin(codexOnly);
    render(<HandoffButton repo={{ ...base, changed: 2 }} />);
    expect(sdk.can).toHaveBeenCalledWith("handoff.Start");
    expect(sdk.call).not.toHaveBeenCalled();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it.each([{ conflicted: 2, changed: 2 }, { ahead: 1, behind: 3 }])("offers a merge when the checkout needs one", async (state) => {
    plugin(codexOnly);
    render(<HandoffButton repo={{ ...base, ...state }} />);
    expect(await screen.findByRole("button", { name: "Merge with Codex" })).toBeTruthy();
  });

  it("sends the merge constraints and conflicts with the handoff", async () => {
    plugin(codexOnly);
    render(<HandoffButton repo={{ ...base, conflicted: 1 }} />);
    await userEvent.click(await screen.findByRole("button", { name: "Merge with Codex" }));
    await waitFor(() => expect(started()).toBeTruthy());
    expect(started().prompt).toContain("1 conflicted file(s)");
    expect(started().prompt).toContain("don't rebase or force anything");
  });

  it.each([{}, { ahead: 2 }])("offers no handoff for a clean checkout", (state) => {
    plugin(codexOnly);
    render(<HandoffButton repo={{ ...base, ...state }} />);
    expect(sdk.call).not.toHaveBeenCalled();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("hands off with the saved defaults and asks for a toast when it ends", async () => {
    plugin(codexOnly);
    render(<HandoffButton repo={{ ...base, changed: 2 }} />);
    await userEvent.click(await screen.findByRole("button", { name: "Commit with Codex" }));
    await waitFor(() => expect(sdk.watchJob).toHaveBeenCalledWith("job-1", { title: "Commit with Codex", description: base.name }));
    expect(started()).toMatchObject({ repoPath: base.path });
    expect(started().provider).toBeUndefined();
  });

  it("opens the form with the reason when a quick handoff does not start", async () => {
    plugin(codexOnly, () => Promise.reject(new Error("Codex is signed out")));
    render(<HandoffButton repo={{ ...base, changed: 2 }} />);
    await userEvent.click(await screen.findByRole("button", { name: "Commit with Codex" }));
    await waitFor(() => expect(sdk.openDialog).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ title: "Commit with Codex" })));
    const [draw] = sdk.openDialog.mock.lastCall!;
    render(draw(() => {}));
    expect(screen.getByText("It did not start as saved: Codex is signed out")).toBeTruthy();
  });

  it("blocks both launch buttons until a quick handoff has finished", async () => {
    const pending = deferred<{ id: string }>();
    plugin(codexOnly, () => pending.promise);
    const { rerender } = render(<HandoffButton repo={{ ...base, changed: 2 }} />);
    await userEvent.click(await screen.findByRole("button", { name: "Commit with Codex" }));
    const more = screen.getByRole("button", { name: "More handoff options" }) as HTMLButtonElement;
    expect(more.disabled).toBe(true);
    sdk.useJobs.mockReturnValue([{ id: "busy", status: "running" }]);
    await act(async () => pending.resolve({ id: "busy" }));
    expect(more.disabled).toBe(true);
    expect(screen.getByText("Commit with Codex running. Its log is in the Jobs tab.")).toBeTruthy();
    sdk.useJobs.mockReturnValue([{ id: "busy", status: "succeeded" }]);
    rerender(<HandoffButton repo={{ ...base, changed: 2 }} />);
    await waitFor(() => expect(more.disabled).toBe(false));
  });

  it("shares a provider lookup across placements and forgets it when leaving the workspace", async () => {
    plugin(codexOnly);
    const first = render(<>
      <HandoffButton repo={{ ...base, changed: 2 }} />
      <HandoffButton repo={{ ...base, conflicted: 1 }} />
    </>);
    await screen.findByRole("button", { name: "Commit with Codex" });
    expect(screen.getByRole("button", { name: "Merge with Codex" })).toBeTruthy();
    expect(sdk.call).toHaveBeenCalledTimes(1);
    first.unmount();

    const next = deferred<typeof codexOnly>();
    sdk.call.mockReturnValueOnce(next.promise);
    render(<HandoffButton repo={{ ...base, changed: 2 }} />);
    expect(sdk.call).toHaveBeenCalledTimes(2);
    await act(async () => next.resolve({ ...codexOnly, default: "", providers: [] }));
    expect(screen.queryByRole("button")).toBeNull();
  });
});
