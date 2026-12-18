// @vitest-environment jsdom
import { kind } from "@/lib/host";
import { useState } from "react";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { clientPluginApi, pluginApi, type PluginInfo, type SettingsView } from "@/lib/api";
import { usePluginUpdates } from "@/lib/pluginUpdates";
import { PlacementsContext, usePluginPlacements } from "@/plugins/placements";
import { RestartsProvider } from "@/lib/restarts";
import { ServerContext } from "@/lib/serverConnection";
import { emit } from "@/test/events";
import { PluginUpdateNotice } from "./PluginUpdates";
import { RestartReminder } from "./RestartReminder";
import SettingsPanel from "./SettingsPanel";

const permissions = vi.hoisted(() => ({ install: true, transports: true }));
vi.mock("@/lib/host", async (original) => ({
  ...await original<typeof import("@/lib/host")>(),
  onEvent: (await import("@/test/events")).onEvent,
  can: () => permissions.install,
  capabilities: permissions,
}));
vi.mock("@/lib/api", async (original) => ({
  ...await original<typeof import("@/lib/api")>(),
  pluginApi: { list: vi.fn(), offers: vi.fn(), install: vi.fn() },
  clientPluginApi: { list: vi.fn(), offers: vi.fn(), install: vi.fn() },
  appUpdateApi: { notes: vi.fn().mockResolvedValue([]) },
  serverApi: { notes: vi.fn().mockResolvedValue([]) },
}));

const plugin = (id: string, name: string, version = "0.1.1"): PluginInfo => ({
  id, name, version, description: "", state: "running", enabled: true, message: "", canRollback: false,
  dependencies: { required: [], optional: [] }, incompatible: [], settings: null, features: [], tools: [],
  placements: [{ id: "page", slot: "page", component: "Page", label: name, description: "", order: null, display: "",
    columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "" }],
});
const offer = (name: string, from = "0.1.1", version = "0.1.4") => ({ name, from, version, url: "", description: "" });
const web = plugin("web", "Web access");

function Workspace({ server = "vps" }: { server?: string }) {
  const updates = usePluginUpdates();
  const { uiChanges } = usePluginPlacements(updates.server.plugins, updates.client.plugins);
  const [section, setSection] = useState("appearance");
  const [transportsOnly, setTransportsOnly] = useState(false);
  return (
    <ServerContext.Provider value={{ target: { id: server, transport: "ssh" }, label: server, local: false, status: "connected" }}>
      <RestartsProvider>
        <PluginUpdateNotice updates={updates} onReview={() => setSection("updates")} />
        <RestartReminder uiChanges={uiChanges} />
        <SettingsPanel settings={{} as SettingsView} theme="system" onThemeChange={vi.fn()} header="" onHeaderChange={vi.fn()}
          transportsOnly={transportsOnly} onTransportsOnlyChange={setTransportsOnly}
          section={section} onSectionChange={setSection} pluginUpdates={updates} />
      </RestartsProvider>
    </ServerContext.Provider>
  );
}

it("only offers agent settings when a plugin supplies a section", async () => {
  const agentSettings = { ...web.placements[0], id: "settings", plugin: "agents", version: "1.0.0", slot: "settings.section", category: "agents" };
  const { rerender } = render(<PlacementsContext.Provider value={[agentSettings]}><Workspace /></PlacementsContext.Provider>);
  expect(screen.getByRole("tab", { name: "Agents" })).toBeTruthy();
  rerender(<PlacementsContext.Provider value={[]}><Workspace /></PlacementsContext.Provider>);
  expect(screen.queryByRole("tab", { name: "Agents" })).toBeNull();
  expect(await screen.findByRole("tab", { name: /Updates/ })).toBeTruthy();
});

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
  permissions.install = permissions.transports = true;
  vi.mocked(pluginApi.list).mockResolvedValue([web, plugin("git", "Git", "2.0.0")]);
  vi.mocked(pluginApi.offers).mockResolvedValue({
    web: offer("Web access"), git: offer("Git"), deploy: offer("Deploy", ""),
  });
  vi.mocked(clientPluginApi.list).mockResolvedValue([plugin("ssh", "SSH")]);
  vi.mocked(clientPluginApi.offers).mockResolvedValue({ ssh: offer("SSH") });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("filters desktop transports using the installed form and the catalogue, even when disabled", async () => {
  const user = userEvent.setup();
  const ssh = plugin("ssh", "SSH");
  ssh.enabled = false;
  ssh.placements[0].slot = "connection.targetForm";
  vi.mocked(clientPluginApi.list).mockResolvedValue([ssh, plugin("other", "Other plugin")]);
  vi.mocked(clientPluginApi.offers).mockResolvedValue({
    tailscale: { ...offer("Tailscale", ""), transport: true },
    tools: offer("Tools", ""),
  });
  render(<Workspace />);
  await user.click(screen.getByRole("tab", { name: "Plugins" }));
  await user.click(await screen.findByRole("button", { name: "Transports" }));
  expect(await screen.findByRole("button", { name: "Install Tailscale" })).toBeTruthy();
  expect(screen.getByText("SSH")).toBeTruthy();
  expect(screen.queryByText("Other plugin")).toBeNull();
  expect(screen.queryByRole("button", { name: "Install Tools" })).toBeNull();
  expect(screen.queryByRole("heading", { name: "On vps" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "All plugins" }));
  expect(screen.getByRole("heading", { name: "On vps" })).toBeTruthy();
  expect(screen.getByText("Other plugin")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Install Tools" })).toBeTruthy();
});

it("reviews only installed, matching updates and clears each one on the right host", async () => {
  const user = userEvent.setup();
  render(<Workspace />);
  await user.click(await screen.findByRole("button", { name: "Review 2 updates" }));
  expect(screen.getByRole("tab", { name: /Updates.*2 plugin updates available/ }).getAttribute("aria-selected")).toBe("true");
  expect(within(screen.getByRole("group", { name: "In this app" })).getByText("SSH")).toBeTruthy();
  const server = within(screen.getByRole("group", { name: "On vps" }));
  expect(server.queryByText("Git")).toBeNull();
  expect(server.queryByText("Deploy")).toBeNull();
  await user.click(server.getByRole("button", { name: "Update Web access" }));
  expect(pluginApi.install).not.toHaveBeenCalled();
  vi.mocked(pluginApi.list).mockResolvedValue([{ ...web, version: "0.1.4" }]);
  await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Update" }));
  expect(pluginApi.install).toHaveBeenCalledWith("web", "0.1.4");
  expect(clientPluginApi.install).not.toHaveBeenCalled();
  expect(await screen.findByRole("button", { name: kind === "web" ? "Reload page" : "Restart app" })).toBeTruthy();
  expect(screen.getByRole("tab", { name: /Updates.*1 plugin update available/ })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Update Web access" })).toBeNull();
  await user.click(screen.getByRole("tab", { name: "Plugins" }));
  expect(pluginApi.offers).toHaveBeenCalledTimes(1);
  expect(clientPluginApi.offers).toHaveBeenCalledTimes(1);
});

it("dismisses specific releases per server and keeps the Settings count visible", async () => {
  const user = userEvent.setup();
  permissions.transports = false;
  const view = render(<Workspace />);
  await user.click(await screen.findByRole("button", { name: "Dismiss these plugin updates" }));
  const review = () => screen.queryByRole("button", { name: "Review update" });
  expect(review()).toBeNull();
  view.rerender(<Workspace key="other" server="other" />);
  await waitFor(() => expect(review()).toBeTruthy());
  view.rerender(<Workspace key="vps" />);
  await user.click(await screen.findByRole("tab", { name: /1 plugin update available/ }));
  expect(review()).toBeNull();
  vi.mocked(pluginApi.offers).mockResolvedValue({ web: offer("Web access", "0.1.1", "0.1.5") });
  await user.click(screen.getByRole("button", { name: "Check for plugin updates" }));
  await waitFor(() => expect(review()).toBeTruthy());
  expect(clientPluginApi.offers).not.toHaveBeenCalled();
});

it("only asks to reload when a connection plugin also adds UI outside the live server picker", async () => {
  vi.mocked(clientPluginApi.list).mockResolvedValue([]);
  render(<Workspace />);
  await screen.findByRole("button", { name: "Review update" });

  const ssh = plugin("ssh", "SSH");
  const form = { ...ssh.placements[0], slot: "connection.targetForm" };
  vi.mocked(clientPluginApi.list).mockResolvedValue([{ ...ssh, placements: [form] }]);
  await act(async () => emit("plugin.state", {}));
  await screen.findByRole("button", { name: "Review 2 updates" });
  expect(screen.queryByRole("button", { name: "Dismiss the restart reminder" })).toBeNull();

  vi.mocked(clientPluginApi.list).mockResolvedValue([{ ...ssh, placements: [form, ...ssh.placements] }]);
  await act(async () => emit("plugin.state", {}));
  expect(await screen.findByRole("button", { name: "Dismiss the restart reminder" })).toBeTruthy();
});

it("offers a reload for a plugin updated elsewhere, respects dismissal and reports a newer change", async () => {
  const user = userEvent.setup();
  vi.mocked(pluginApi.list).mockResolvedValue([web]);
  const name = kind === "web" ? "Reload page" : "Restart app";
  const reportVersion = async (version: string) => {
    vi.mocked(pluginApi.list).mockResolvedValue([{ ...web, version }]);
    await act(async () => emit("plugin.state", {}));
  };
  render(<Workspace />);
  await screen.findByRole("button", { name: "Review 2 updates" });
  expect(screen.queryByRole("button", { name })).toBeNull();
  await reportVersion("0.1.4");
  expect(screen.getByRole("button", { name })).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Dismiss the restart reminder" }));
  await reportVersion("0.1.4");
  expect(screen.queryByRole("button", { name })).toBeNull();
  await reportVersion("0.1.5");
  expect(screen.getByRole("button", { name })).toBeTruthy();
  await reportVersion(web.version);
  expect(screen.queryByRole("button", { name })).toBeNull();
});

it("refreshes periodically, handles external installs and cleans up on disconnect", async () => {
  vi.useFakeTimers();
  const view = render(<Workspace />);
  await act(async () => {});
  vi.mocked(pluginApi.list).mockResolvedValue([]);
  act(() => emit("plugin.state", {}));
  await act(async () => {});
  expect(screen.getByRole("button", { name: "Review update" })).toBeTruthy();
  expect(pluginApi.offers).toHaveBeenCalledTimes(1);
  vi.mocked(clientPluginApi.offers).mockResolvedValue({});
  await act(() => vi.advanceTimersByTimeAsync(6 * 60 * 60 * 1000));
  expect(screen.queryByRole("button", { name: /Review/ })).toBeNull();
  view.unmount();
  await vi.advanceTimersByTimeAsync(6 * 60 * 60 * 1000);
  expect(clientPluginApi.offers).toHaveBeenCalledTimes(2);
});

it("makes no catalogue calls in a browser without install permission", async () => {
  permissions.transports = permissions.install = false;
  render(<Workspace />);
  await act(async () => {});
  expect(pluginApi.offers).not.toHaveBeenCalled();
  expect(clientPluginApi.offers).not.toHaveBeenCalled();
  expect(clientPluginApi.list).not.toHaveBeenCalled();
  expect(screen.queryByRole("tab", { name: /Updates/ })).toBeNull();
});

it("shows a check failure alongside any offers from the other installation", async () => {
  vi.mocked(pluginApi.offers).mockRejectedValue(new Error("offline"));
  const user = userEvent.setup();
  render(<Workspace />);
  await user.click(await screen.findByRole("button", { name: "Review update" }));
  expect(screen.getByRole("alert").textContent).toContain("plugin catalogue is unavailable");
  expect(screen.getByText("offline").closest("details")?.open).toBe(false);
  await user.click(screen.getByText("Technical details"));
  expect(screen.getByText("offline").closest("details")?.open).toBe(true);
  expect(screen.getByRole("button", { name: "Update SSH" })).toBeTruthy();
  expect(screen.queryByText("All plugins are up to date.")).toBeNull();
  vi.mocked(pluginApi.offers).mockResolvedValue({ web: offer("Web access") });
  await user.click(screen.getByRole("button", { name: "Check for plugin updates" }));
  expect(await screen.findByRole("button", { name: "Update Web access" })).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("requires a new review if a catalogue refresh changes the offered version", async () => {
  permissions.transports = false;
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const user = userEvent.setup();
  render(<Workspace />);
  await user.click(await screen.findByRole("button", { name: "Review update" }));
  await user.click(screen.getByRole("button", { name: "Update Web access" }));
  expect((await screen.findByRole("dialog")).textContent).toContain("0.1.4");
  vi.mocked(pluginApi.offers).mockResolvedValue({ web: offer("Web access", "0.1.1", "0.1.5") });
  await act(() => vi.advanceTimersByTimeAsync(6 * 60 * 60 * 1000));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(pluginApi.install).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Update Web access" }));
  expect((await screen.findByRole("dialog")).textContent).toContain("0.1.5");
});
