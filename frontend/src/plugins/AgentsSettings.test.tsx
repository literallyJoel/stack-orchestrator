// @vitest-environment jsdom
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { emit } from "@/test/events";
import { AgentsCard } from "../../../plugins/agents/ui/src/AgentsCard.jsx";

// The SDK is the boundary: the plugin's methods and events are played here.
const sdk = vi.hoisted(() => ({
  can: vi.fn((_method: string) => true),
  call: vi.fn(),
  useJobs: vi.fn((): { id: string; status: string; error?: string }[] => []),
  host: {
    capabilities: { terminal: true },
    copyText: vi.fn(),
    openURL: vi.fn(),
    openTerminal: vi.fn(),
  },
  openDialog: vi.fn(),
}));
// The shared parts are the SDK's own; their dialogs open through the mocked openDialog.
vi.mock("@/plugins/dialogs", () => ({ openDialog: sdk.openDialog }));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const events = await import("@/test/events");
  return { ...sdk, ...(await import("@/plugins/parts")), onEvent: (name: string, fn: (data: unknown) => void) => events.onEvent(name, (event) => fn(event.data)) };
});

const claude = {
  id: "claude", name: "Claude Code", installed: true, path: "/bin/claude", version: "2.1.0", install: "npm install -g @anthropic-ai/claude-code",
  docs: "", npmFound: true, signedIn: false, account: "", home: "/app/agents/claude",
};

/** Answers the plugin's methods; a method not listed is a test mistake. */
function plugin(methods: Record<string, (...args: unknown[]) => unknown>) {
  sdk.call.mockImplementation((method: string, ...args: unknown[]) => {
    if (!(method in methods)) throw new Error(`unexpected call ${method}`);
    return Promise.resolve(methods[method](...args));
  });
}

describe("Agent tools card", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    sdk.useJobs.mockReset();
    sdk.host.capabilities.terminal = true;
  });

  it("keeps account details and sign-in controls private without agents.Status", () => {
    sdk.can.mockReturnValueOnce(false);
    render(<AgentsCard />);
    expect(screen.getByText(/Only administrators/)).toBeTruthy();
    expect(sdk.call).not.toHaveBeenCalled();
  });

  it("offers to install a tool that is missing, and shows its command", async () => {
    plugin({ "agents.Status": () => [{ ...claude, installed: false, version: "" }] });
    render(<AgentsCard />);
    expect(await screen.findByText("Not installed")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Install" })).toBeTruthy();
    expect(screen.getByText(claude.install)).toBeTruthy();
  });

  it("offers an upgrade for OpenCode 1, then enables sign-in after checking the new CLI", async () => {
    let version = "1.19.6";
    const docs = "https://opencode.ai/docs/";
    plugin({
      "agents.Status": () => [{ ...claude, id: "opencode", name: "OpenCode", docs, version }],
    });
    render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Installation guide" }));
    expect(sdk.host.openURL).toHaveBeenCalledWith(docs);
    expect(screen.queryByRole("button", { name: "Sign in" })).toBeNull();
    version = "opencode v2.5.1";
    await userEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByRole("button", { name: "Sign in" })).toBeTruthy();
  });

  it("removes expired codes, reports failure once and lets the user retry and close", async () => {
    const login = vi.fn()
      .mockReturnValueOnce({ agent: "claude", state: "waiting", code: "ABCD-EFGH" })
      .mockReturnValueOnce({ agent: "claude", state: "failed", message: "Timed out" });
    plugin({ "agents.Status": () => [claude], "agents.Login": login });
    render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    await screen.findByText("ABCD-EFGH");
    act(() => emit("agents.login", { agent: "claude", state: "failed", code: "ABCD-EFGH", message: "The sign-in did not finish." }));
    expect(screen.getAllByText("The sign-in did not finish.")).toHaveLength(1);
    expect(screen.queryByText("ABCD-EFGH")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Timed out")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.getByRole("button", { name: "Sign in" })).toBeTruthy();
  });

  it("installs only after the user confirms the command", async () => {
    plugin({ "agents.Status": () => [{ ...claude, installed: false }], "agents.Install": () => ({ id: "job-1" }) });
    sdk.openDialog.mockResolvedValue(true);
    const { rerender } = render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Install" }));
    expect(sdk.openDialog).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ description: expect.stringContaining(claude.install) }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("agents.Install", "claude"));
    expect(await screen.findByText("Installing…")).toBeTruthy();
    sdk.useJobs.mockReturnValue([{ id: "job-1", status: "failed", error: "Install failed" }]);
    rerender(<AgentsCard />);
    expect(await screen.findByText("Install failed")).toBeTruthy();
  });

  it("shows whose account a tool is signed in to, and logs out after confirmation", async () => {
    plugin({
      "agents.Status": () => [{ ...claude, signedIn: true, account: "me@example.com" }],
      "agents.Logout": () => undefined,
    });
    sdk.openDialog.mockResolvedValue(true);
    render(<AgentsCard />);
    expect(await screen.findByText("Signed in · me@example.com")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Switch account" })).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Log out" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("agents.Logout", "claude"));
  });

  it("shows the sign-in page and code from the first answer and from later events", async () => {
    plugin({
      "agents.Status": () => [claude],
      "agents.Login": () => ({ agent: "claude", state: "waiting", url: "https://auth.example.com/login", code: "", needsCode: false, message: "" }),
    });
    render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    await userEvent.click(await screen.findByRole("button", { name: "Open in browser" }));
    expect(sdk.host.openURL).toHaveBeenCalledWith("https://auth.example.com/login");

    // Another agent's sign-in is not this panel's.
    act(() => emit("agents.login", { agent: "codex", state: "waiting", url: "", code: "OTHER-CODE", needsCode: false, message: "" }));
    act(() => emit("agents.login", { agent: "claude", state: "waiting", url: "https://auth.example.com/login", code: "ABCD-EFGH", needsCode: false, message: "" }));
    expect(await screen.findByText("ABCD-EFGH")).toBeTruthy();
    expect(screen.queryByText("OTHER-CODE")).toBeNull();
  });

  it("sends a pasted code back to the sign-in", async () => {
    plugin({
      "agents.Status": () => [claude],
      "agents.Login": () => ({ agent: "claude", state: "waiting", url: "https://auth.example.com/login", code: "", needsCode: true, message: "" }),
      "agents.LoginSubmit": () => undefined,
    });
    render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    await userEvent.type(await screen.findByLabelText("Sign-in code"), "the-code");
    await userEvent.click(screen.getByRole("button", { name: "Submit" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("agents.LoginSubmit", "claude", "the-code"));
  });

  it("signs in with a terminal by running the command the plugin gives", async () => {
    plugin({ "agents.Status": () => [claude], "agents.SignInCommand": () => "CLAUDE_CONFIG_DIR='/app' claude auth login" });
    render(<AgentsCard />);
    await userEvent.click(await screen.findByRole("button", { name: "More sign-in options" }));
    await userEvent.click(screen.getByRole("button", { name: "Sign in with Terminal" }));
    await waitFor(() => expect(sdk.host.openTerminal).toHaveBeenCalledWith("CLAUDE_CONFIG_DIR='/app' claude auth login"));
  });

  it("waits for slow terminal sign-in checks and stops polling once signed in", async () => {
    let finish!: (agents: typeof claude[]) => void;
    const pending = new Promise<typeof claude[]>((resolve) => { finish = resolve; });
    const status = vi.fn().mockReturnValueOnce([claude]).mockReturnValueOnce([claude]).mockReturnValue(pending);
    plugin({ "agents.Status": status, "agents.SignInCommand": () => "claude auth login" });
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      render(<AgentsCard />);
      await userEvent.click(await screen.findByRole("button", { name: "More sign-in options" }));
      await userEvent.click(screen.getByRole("button", { name: "Sign in with Terminal" }));
      await waitFor(() => expect(status).toHaveBeenCalledTimes(2));

      await act(async () => { vi.advanceTimersByTime(3000); });
      expect(status).toHaveBeenCalledTimes(3);
      await act(async () => { vi.advanceTimersByTime(6000); });
      expect(status).toHaveBeenCalledTimes(3);

      await act(async () => finish([{ ...claude, signedIn: true, account: "me@example.com" }]));
      expect(screen.getByText("Signed in · me@example.com")).toBeTruthy();
      await act(async () => { vi.advanceTimersByTime(6000); });
      expect(status).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it("offers no terminal sign-in where the host has no terminal", async () => {
    sdk.host.capabilities.terminal = false;
    plugin({ "agents.Status": () => [claude] });
    render(<AgentsCard />);
    expect(await screen.findByRole("button", { name: "Sign in" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "More sign-in options" })).toBeNull();
  });
});
