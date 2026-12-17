// @vitest-environment jsdom
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { emit } from "@/test/events";
import Relay from "../../../plugins/mcp/ui/src/Relay.jsx";

// The SDK is the boundary: the desktop part's methods and events are played here.
const sdk = vi.hoisted(() => ({ call: vi.fn(), toast: vi.fn(), host: { copyText: vi.fn() } }));
vi.mock("@/plugins/dialogs", () => ({ openDialog: vi.fn() }));
vi.mock("@stack-orchestrator/ui-sdk", async () => {
  const events = await import("@/test/events");
  return { ...sdk, ...(await import("@/plugins/parts")), onEvent: (name: string, fn: (data: unknown) => void) => events.onEvent(name, (event) => fn(event.data)) };
});

const status = {
  manual: false,
  running: false,
  url: "http://127.0.0.1:47138/mcp",
  agents: [
    { id: "claude", name: "Claude Code", path: "/h/.claude.json", state: "missing", selected: true },
    { id: "codex", name: "Codex", path: "/h/.codex/config.toml", state: "missing", selected: false },
  ],
};

/** Answers the desktop part's methods; a method not listed is a test mistake. */
function part(methods: Record<string, (...args: unknown[]) => unknown>) {
  const answers: Record<string, (...args: unknown[]) => unknown> = { "mcp.RelayStatus": () => status, ...methods };
  sdk.call.mockImplementation((method: string, ...args: unknown[]) => {
    if (!(method in answers)) throw new Error(`unexpected call ${method}`);
    return Promise.resolve(answers[method](...args));
  });
}

describe("Agents on this computer", () => {
  beforeEach(() => vi.clearAllMocks());

  it("saves exactly the agents and manual setting the user chose", async () => {
    part({ "mcp.RelayApply": () => [] });
    render(<Relay />);
    const user = userEvent.setup();
    expect(await screen.findByText("/h/.codex/config.toml")).toBeTruthy();
    await user.click(screen.getByRole("checkbox", { name: "Codex /h/.codex/config.toml" }));
    await user.click(screen.getByRole("checkbox", { name: "Claude Code /h/.claude.json" }));
    await user.click(screen.getByRole("checkbox", { name: "Allow manual MCP configuration" }));
    await user.click(screen.getByRole("button", { name: "Save local agent connections" }));
    await waitFor(() => expect(sdk.call).toHaveBeenCalledWith("mcp.RelayApply", ["codex"], true));
  });

  it("copies the token only while manual connections are on, from the part's answer", async () => {
    let current = status;
    part({ "mcp.RelayStatus": () => current, "mcp.RelayToken": () => "s3cret-token" });
    render(<Relay />);
    await screen.findByText("Claude Code");
    expect(screen.queryByRole("button", { name: "Copy bearer token" })).toBeNull();

    current = { ...status, manual: true, running: true };
    emit("mcp.relayChanged", current);
    await userEvent.click(await screen.findByRole("button", { name: "Copy bearer token" }));
    await waitFor(() => expect(sdk.host.copyText).toHaveBeenCalledWith("s3cret-token"));
  });

  it("says what to install when this computer has no desktop part to answer", async () => {
    sdk.call.mockRejectedValue(new Error("method not found: mcp.RelayStatus"));
    render(<Relay />);
    expect((await screen.findByRole("alert")).textContent).toContain("Settings → Plugins → This computer");
    await userEvent.click(screen.getByText("Error details"));
    expect(screen.getByText(/method not found/)).toBeTruthy();
  });
});
