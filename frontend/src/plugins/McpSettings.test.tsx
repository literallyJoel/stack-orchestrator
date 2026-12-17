// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { emit } from "@/test/events";
import { McpCard } from "../../../plugins/mcp/ui/src/McpCard.jsx";

// The SDK is the boundary: the plugin's methods and events are played here.
const sdk = vi.hoisted(() => ({ can: vi.fn((_method: string) => true), call: vi.fn(), openDialog: vi.fn() }));
// The shared parts are the SDK's own; their dialogs open through the mocked openDialog.
vi.mock("@/plugins/dialogs", () => ({ openDialog: sdk.openDialog }));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const events = await import("@/test/events");
  return { ...sdk, ...(await import("@/plugins/parts")), onEvent: (name: string, fn: (data: unknown) => void) => events.onEvent(name, (event) => fn(event.data)) };
});

const off = {
  enabled: false,
  running: false,
  url: "http://127.0.0.1:47137/mcp",
  hasToken: false,
  targets: { agents: [] as string[] },
  agents: [
    { id: "claude", name: "Claude Code", path: "/h/.claude.json", state: "stale" },
    { id: "codex", name: "Codex", path: "/h/.codex/config.toml", state: "missing" },
  ],
};
const on = { ...off, enabled: true, running: true };

const actions = [
  { name: "stack_up", description: "Starts the stack.", interrupts: false, ask: false },
  { name: "overlay_discard", description: "Throws away an overlay.", interrupts: true, ask: true },
];

/** Answers the plugin's methods; a method not listed is a test mistake. */
function plugin(methods: Record<string, (...args: unknown[]) => unknown>) {
  const answers: Record<string, (...args: unknown[]) => unknown> = {
    "mcp.Status": () => on,
    "mcp.Audit": () => [],
    "mcp.Actions": () => [],
    ...methods,
  };
  sdk.call.mockImplementation((method: string, ...args: unknown[]) => {
    if (!(method in answers)) throw new Error(`unexpected call ${method}`);
    return Promise.resolve(answers[method](...args));
  });
}

describe("MCP settings", () => {
  beforeEach(() => { vi.clearAllMocks(); sdk.can.mockReturnValue(true); });

  it("shows status and tool policy without offering changes to a viewer", async () => {
    sdk.can.mockImplementation((method) => ["mcp.Status", "mcp.Actions", "mcp.Audit"].includes(method));
    plugin({ "mcp.Actions": () => actions });
    render(<McpCard />);
    expect(await screen.findByText("stack_up")).toBeTruthy();
    expect(screen.getByText(/connection is running/)).toBeTruthy();
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.queryByRole("button", { name: "Turn off" })).toBeNull();
  });

  it("offers to turn the connection on when it is off, and hides the steps", async () => {
    let status = off;
    plugin({ "mcp.Status": () => status, "mcp.Enable": () => (status = on) });
    render(<McpCard />);
    expect(screen.queryByText("Choose which agents connect")).toBeNull();
    await userEvent.click(await screen.findByRole("button", { name: "Turn on" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("mcp.Enable"));
    expect(await screen.findByText("Choose which agents connect")).toBeTruthy();
  });

  it("turns the connection off only after the user confirms", async () => {
    plugin({ "mcp.Disable": () => undefined });
    sdk.openDialog.mockResolvedValue(true);
    render(<McpCard />);
    await userEvent.click(await screen.findByRole("button", { name: "Turn off" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("mcp.Disable"));
  });

  it("shows a change as unapplied and requires a review before Apply", async () => {
    plugin({ "mcp.Preview": () => [{ target: "Codex (everywhere)", path: "/h/.codex/config.toml", action: "add", snippet: "[mcp_servers.stack-orchestrator]" }] });
    render(<McpCard />);
    const user = userEvent.setup();
    fireEvent.click(await screen.findByRole("switch", { name: "Connect Codex" }));
    expect(await screen.findByText("1 unapplied change")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Connect now" })).toBeNull();
    expect(screen.getByRole("button", { name: "Apply" }).hasAttribute("disabled")).toBe(true);
    await user.click(screen.getByRole("button", { name: "Review" }));
    expect(await screen.findByText("[mcp_servers.stack-orchestrator]")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Apply" }).hasAttribute("disabled")).toBe(false);
  });

  it("flags an agent whose config lists an old server, and connecting it fixes that", async () => {
    plugin({ "mcp.Preview": () => [], "mcp.Apply": () => [] });
    render(<McpCard />);
    expect(await screen.findByText("Out of date")).toBeTruthy();
    fireEvent.click(screen.getByRole("switch", { name: "Connect Claude Code" }));
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Review" }));
    await user.click(await screen.findByRole("button", { name: "Apply" }));
    expect(await screen.findByText(/Saved. Agents pick this up/)).toBeTruthy();
    expect(sdk.call).toHaveBeenCalledWith("mcp.Apply", { agents: ["claude"] });
  });

  it("connects one agent at once from its row, and not one that is already connected", async () => {
    let status = on;
    plugin({
      "mcp.Status": () => status,
      "mcp.Connect": () => {
        status = { ...on, targets: { agents: ["codex"] }, agents: [off.agents[0], { ...off.agents[1], state: "current" }] };
      },
    });
    render(<McpCard />);
    const row = (await screen.findByText("Codex")).closest("li")!;
    const toggle = within(row).getByRole("switch");
    fireEvent.click(toggle);
    fireEvent.click(toggle);
    await userEvent.click(within(row).getByRole("button", { name: "Connect now" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("mcp.Connect", "codex"));
    expect(await within(row).findByText("Connected")).toBeTruthy();
    expect(within(row).queryByRole("button", { name: "Connect now" })).toBeNull();
    expect(screen.queryByText(/unapplied change/)).toBeNull();
  });

  it("refreshes confirmation policy after another client changes it", async () => {
    let policy = actions;
    plugin({ "mcp.Actions": () => policy });
    render(<McpCard />);
    const ask = await screen.findByRole("switch", { name: "Ask before stack_up" });
    expect(ask.getAttribute("aria-checked")).toBe("false");
    policy = actions.map((a) => ({ ...a, ask: true }));
    emit("mcp.actions", null);
    await waitFor(() => expect(ask.getAttribute("aria-checked")).toBe("true"));
  });

  it("lists the actions with their badges and sets Ask first through the plugin", async () => {
    plugin({ "mcp.Actions": () => actions, "mcp.SetConfirmation": () => undefined });
    render(<McpCard />);
    const row = (await screen.findByText("stack_up")).closest("li")!;
    expect(within(row).getByText("Changes state")).toBeTruthy();
    expect(screen.getByText("Interrupts your work")).toBeTruthy();
    await userEvent.click(within(row).getByRole("switch", { name: "Ask before stack_up" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("mcp.SetConfirmation", "stack_up", true));
  });

  it("lists what agents did, with how each call ended", async () => {
    const at = "2026-12-11T10:00:00Z";
    plugin({
      "mcp.Audit": () => [
        { time: at, client: "claude", tool: "stack_up", result: "ok", outcome: "ok", summary: "Started demo" },
        { time: at, client: "codex", tool: "overlay_discard", result: "declined", outcome: "declined", summary: "Discard x" },
        { time: at, client: "codex", tool: "overlay_activate", result: "failed", outcome: "Workspace changed", summary: "id: y" },
      ],
    });
    render(<McpCard />);
    expect(await screen.findByText("Started demo")).toBeTruthy();
    expect(screen.getByText("Done")).toBeTruthy();
    expect(screen.getByText("Declined")).toBeTruthy();
    expect(screen.getByText("Workspace changed")).toBeTruthy();
    expect(sdk.call).toHaveBeenCalledWith("mcp.Audit", 15);
  });

  it("reads the activity again when the plugin says an agent called", async () => {
    const calls: unknown[] = [];
    plugin({ "mcp.Audit": () => calls });
    render(<McpCard />);
    await screen.findByText("No agent has called yet.");
    calls.push({ time: "2026-12-11T10:00:00Z", client: "claude", tool: "stack_up", result: "ok", outcome: "ok", summary: "Started demo" });
    emit("mcp.audit", calls[0]);
    expect(await screen.findByText("Started demo")).toBeTruthy();
  });

  it("says so when no agent has called", async () => {
    plugin({});
    render(<McpCard />);
    expect(await screen.findByText("No agent has called yet.")).toBeTruthy();
  });

  it("reads the status again when the plugin says it changed", async () => {
    let status = on;
    plugin({ "mcp.Status": () => status });
    render(<McpCard />);
    await screen.findByText("On");
    status = { ...on, running: false };
    emit("mcp.changed", status);
    expect(await screen.findByText("On, but not running")).toBeTruthy();
  });
});
