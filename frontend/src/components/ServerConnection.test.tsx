// @vitest-environment jsdom
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, test, vi } from "vitest";
import { clientPluginApi, connectionApi, type ConnectionState, type PluginInfo } from "@/lib/api";
import { deferred } from "@/test/events";
import TargetForm from "../../../plugins/ssh/ui/src/TargetForm.jsx";
import { ServerConnection, ServerConnectionTrigger } from "./ServerConnection";

vi.mock("@/lib/host", async () => ({ ...await import("@/test/events"), kind: "desktop", capabilities: { transports: true } }));
vi.mock("@/lib/api", () => ({
  connectionApi: { servers: vi.fn(), useServer: vi.fn(), saveServer: vi.fn(), deleteServer: vi.fn(), cancelConnect: vi.fn() },
  clientPluginApi: { list: vi.fn(), available: vi.fn(), offers: vi.fn(), enable: vi.fn(), installCompatible: vi.fn() },
}));
const call = vi.hoisted(() => vi.fn());
vi.mock("@stack-orchestrator/ui-sdk", () => ({ call, onEvent: () => () => {} }));
// The ssh plugin's own form, which the app would import from its chunk.
vi.mock("@/plugins/loader", () => ({ pluginComponent: () => TargetForm }));

const sshPlugin = {
  id: "ssh", version: "0.1.0", enabled: true, incompatible: [],
  placements: [{ id: "server", slot: "connection.targetForm", component: "TargetForm", label: "SSH server", hosts: ["desktop"] }],
} as unknown as PluginInfo;
const ssh = (id: string, label: string, host: string) => ({ id, transport: "ssh", label, settings: { host, command: "" } });
const local: ConnectionState = { target: { id: "local", transport: "local" }, label: "this computer", local: true, status: "connected" };

beforeEach(() => {
  vi.clearAllMocks();
  // A plugin missing from the catalogue too is named by its ID.
  vi.mocked(clientPluginApi.available).mockResolvedValue({ plugins: {} });
  vi.mocked(clientPluginApi.offers).mockResolvedValue({});
});

function openPicker(servers = [ssh("1", "Dev", "dev"), ssh("2", "Staging", "staging")], plugins = [sshPlugin]) {
  vi.mocked(connectionApi.servers).mockResolvedValue(servers);
  vi.mocked(clientPluginApi.list).mockResolvedValue(plugins);
  const user = userEvent.setup();
  render(<ServerConnection state={local}><ServerConnectionTrigger state={local} /></ServerConnection>);
  return user.click(screen.getByRole("button", { name: "Servers · This computer" })).then(() => user);
}

test("closes the recovery picker when automatic reconnection replaces its trigger", async () => {
  vi.mocked(connectionApi.servers).mockResolvedValue([]);
  vi.mocked(clientPluginApi.list).mockResolvedValue([sshPlugin]);
  const user = userEvent.setup();
  const { rerender } = render(
    <ServerConnection state={{ ...local, status: "disconnected" }}>
      <ServerConnectionTrigger>Reconnect</ServerConnectionTrigger>
    </ServerConnection>,
  );
  await user.click(screen.getByRole("button", { name: "Reconnect" }));
  expect(await screen.findByRole("dialog", { name: "Servers" })).toBeTruthy();
  rerender(<ServerConnection state={local}><ServerConnectionTrigger state={local} /></ServerConnection>);
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("an unfinished form stays attached to the sidebar when the workspace reconnects", async () => {
  vi.mocked(connectionApi.servers).mockResolvedValue([]);
  vi.mocked(clientPluginApi.list).mockResolvedValue([sshPlugin]);
  const user = userEvent.setup();
  const picker = (state: ConnectionState) => (
    <ServerConnection state={state}>
      <ServerConnectionTrigger key={state.status} state={state} />
    </ServerConnection>
  );
  const { rerender } = render(picker(local));
  await user.click(screen.getByRole("button", { name: "Servers · This computer" }));
  await user.click(await screen.findByRole("button", { name: "Add SSH server" }));
  await user.type(screen.getByLabelText("SSH host"), "dev");
  rerender(picker({ ...local, status: "disconnected" }));
  rerender(picker(local));
  expect(screen.getByDisplayValue("dev")).toBeTruthy();
  const trigger = screen.getByRole("button", { name: "Servers · This computer" });
  expect(trigger.getAttribute("aria-expanded")).toBe("true");
  await user.click(trigger);
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("a fresh desktop can install a connection plugin and add its first server before local setup", async () => {
  const offer = { version: "0.1.0", from: "", description: "", url: "" };
  vi.mocked(clientPluginApi.offers).mockRejectedValueOnce(new Error("offline")).mockResolvedValue({
    ssh: { ...offer, name: "SSH", transport: true },
    mcp: { ...offer, name: "Agent connection" },
  });
  vi.mocked(clientPluginApi.installCompatible).mockResolvedValue();
  const user = await openPicker([], []);
  await user.click(await screen.findByRole("button", { name: "Try again" }));
  const install = await screen.findByRole("button", { name: "Install SSH" });
  expect(screen.queryByRole("button", { name: "Install Agent connection" })).toBeNull();
  vi.mocked(clientPluginApi.list).mockResolvedValue([sshPlugin]);
  await user.click(install);
  expect(clientPluginApi.installCompatible).toHaveBeenCalledWith("ssh");
  await user.click(await screen.findByRole("button", { name: "Add SSH server" }));
  expect(screen.getByLabelText("SSH host")).toBeTruthy();
});

test("the workspace picker links to transport settings without fetching install prompts", async () => {
  const open = vi.fn();
  vi.mocked(connectionApi.servers).mockResolvedValue([ssh("1", "Dev", "dev")]);
  vi.mocked(clientPluginApi.list).mockResolvedValue([]);
  const user = userEvent.setup();
  render(<ServerConnection state={local}><ServerConnectionTrigger state={local} onManageTransports={open} /></ServerConnection>);
  await user.click(screen.getByRole("button", { name: "Servers · This computer" }));
  expect(await screen.findByText("Transport missing")).toBeTruthy();
  expect(clientPluginApi.offers).not.toHaveBeenCalled();
  expect(clientPluginApi.available).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Manage Transports" }));
  expect(open).toHaveBeenCalledOnce();
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("a disabled connection plugin can be enabled offline without a saved server", async () => {
  vi.mocked(clientPluginApi.offers).mockRejectedValueOnce(new Error("offline"));
  vi.mocked(clientPluginApi.enable).mockResolvedValue();
  const user = await openPicker([], [{ ...sshPlugin, enabled: false, name: "SSH" }]);
  const enable = await screen.findByRole("button", { name: "Enable SSH" });
  vi.mocked(clientPluginApi.list).mockResolvedValue([sshPlugin]);
  await user.click(enable);
  expect(clientPluginApi.enable).toHaveBeenCalledWith("ssh");
  expect(await screen.findByRole("button", { name: "Add SSH server" })).toBeTruthy();
});

test("shows the saved servers and connects to the chosen one", async () => {
  const connected = deferred<void>();
  vi.mocked(connectionApi.useServer).mockReturnValue(connected.promise);
  const user = await openPicker();
  const servers = within(await screen.findByRole("list", { name: "Saved servers" }));
  expect(await servers.findByRole("button", { name: "Connect to Dev" })).toBeTruthy();
  await user.click(servers.getByRole("button", { name: "Connect to Staging" }));
  expect(connectionApi.useServer).toHaveBeenCalledWith("2");
  expect(screen.getByRole("status").textContent).toBe("Connecting to Staging…");
  await act(async () => connected.resolve());
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("cancelling a connection suppresses only that attempt's late error", async () => {
  const connection = deferred<void>();
  vi.mocked(connectionApi.useServer)
    .mockReturnValueOnce(connection.promise.then(() => { throw new Error("the connection ended: context canceled"); }))
    .mockRejectedValueOnce(new Error("Check the remote login"));
  vi.mocked(connectionApi.cancelConnect).mockResolvedValueOnce();
  const user = await openPicker();
  await user.click(await screen.findByRole("button", { name: "Connect to Dev" }));
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  expect(connectionApi.cancelConnect).toHaveBeenCalledOnce();
  expect(screen.getByRole("status").textContent).toBe("Cancelling…");
  await act(async () => connection.resolve());
  const retry = await screen.findByRole("button", { name: "Connect to Dev" });
  expect(screen.queryByRole("alert")).toBeNull();
  await user.click(retry);
  expect((await screen.findByRole("alert")).textContent).toBe("Check the remote login");
});

test("saves a server with the settings its transport's form gives", async () => {
  vi.mocked(connectionApi.saveServer).mockResolvedValue({} as never);
  const user = await openPicker([]);
  await user.click(await screen.findByRole("button", { name: "Add SSH server" }));
  await user.type(screen.getByLabelText("SSH host"), " you@vps ");
  await user.click(screen.getByRole("button", { name: "Save server" }));
  expect(connectionApi.saveServer).toHaveBeenCalledWith({ id: "", transport: "ssh", label: "you@vps", settings: { host: "you@vps", command: "" } });
});

test("chooses a transport from one Add server menu and keeps the picker open", async () => {
  const other = { ...sshPlugin, id: "other", placements: [{ ...sshPlugin.placements[0], label: "Other server" }] };
  const user = await openPicker([], [sshPlugin, other]);
  const add = await screen.findByRole("button", { name: "Add server" });
  expect(screen.queryByRole("button", { name: "Add SSH server" })).toBeNull();
  await user.click(add);
  expect(await screen.findByRole("menuitem", { name: "SSH server" })).toBeTruthy();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("menu")).toBeNull();
  expect(document.activeElement).toBe(add);
  await user.keyboard("{ArrowDown}");
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "Other server" })));
  await user.keyboard("{Enter}");
  await user.type(await screen.findByLabelText("SSH host"), "dev");
  await user.click(screen.getByRole("button", { name: "Save server" }));
  expect(connectionApi.saveServer).toHaveBeenCalledWith(expect.objectContaining({ transport: "other" }));
});

test("edits a saved server in its transport's form, starting from its settings", async () => {
  vi.mocked(connectionApi.saveServer).mockResolvedValue({} as never);
  const user = await openPicker([ssh("1", "Dev", "dev")]);
  await user.click(await screen.findByRole("button", { name: "Edit Dev" }));
  expect((screen.getByLabelText("SSH host") as HTMLInputElement).value).toBe("dev");
  await user.type(screen.getByLabelText("SSH host"), ".example.com");
  await user.click(screen.getByRole("button", { name: "Save server" }));
  expect(connectionApi.saveServer).toHaveBeenCalledWith({ id: "1", transport: "ssh", label: "Dev", settings: { host: "dev.example.com", command: "" } });
});

test("clears the save error as soon as the user corrects the draft", async () => {
  vi.mocked(connectionApi.saveServer).mockRejectedValueOnce(new Error("Enter a host"));
  const user = await openPicker([]);
  await user.click(await screen.findByRole("button", { name: "Add SSH server" }));
  const host = screen.getByLabelText("SSH host");
  await user.type(host, " ");
  await user.click(screen.getByRole("button", { name: "Save server" }));
  expect((await screen.findByRole("alert")).textContent).toBe("Enter a host");
  await user.type(host, "dev");
  expect(screen.queryByRole("alert")).toBeNull();
});

test("editing a server disarms removal until the user confirms again", async () => {
  const user = await openPicker();
  await user.click(await screen.findByRole("button", { name: "Edit Dev" }));
  await user.click(screen.getByRole("button", { name: "Remove server" }));
  await user.type(screen.getByLabelText("SSH host"), ".example.com");
  expect(screen.queryByRole("button", { name: "Confirm removal" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Remove server" }));
  expect(connectionApi.deleteServer).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Confirm removal" }));
  expect(connectionApi.deleteServer).toHaveBeenCalledWith("1");
});

test("offers no way to add or edit a server whose transport plugin is not running", async () => {
  await openPicker([ssh("1", "Dev", "dev")], []);
  expect(await screen.findByText(/^Needs the/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Edit Dev" })).toBeNull();
  expect(screen.queryByRole("button", { name: /^Add / })).toBeNull();
});

test("offers to install the server in the form of the server whose connection failed for lack of it", async () => {
  const noServer = "exit status 127: command not found. The server is not installed on dev. Edit the server and choose Install the server on this host, or set the server command to its full path";
  vi.mocked(connectionApi.useServer).mockRejectedValue(new Error(noServer));
  call.mockResolvedValue({ command: "~/'.local/bin/stack-orchestrator-server'" });
  const user = await openPicker();
  await user.click(await screen.findByRole("button", { name: "Connect to Dev" }));
  await user.click(await screen.findByRole("button", { name: "Edit Staging" }));
  expect(screen.queryByRole("button", { name: "Install the server on this host" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Back" }));

  await user.click(await screen.findByRole("button", { name: "Edit Dev" }));
  await user.click(screen.getByRole("button", { name: "Install the server on this host" }));
  expect(call).toHaveBeenCalledWith("ssh.InstallServer", { host: "dev" });
  expect(await screen.findByText("Installed. Save the server, then connect.")).toBeTruthy();
  // The saved server runs the installed program, whatever the host's PATH holds.
  vi.mocked(connectionApi.saveServer).mockResolvedValue({} as never);
  await user.click(screen.getByRole("button", { name: "Save server" }));
  expect(connectionApi.saveServer).toHaveBeenCalledWith({ id: "1", transport: "ssh", label: "Dev", settings: { host: "dev", command: "~/'.local/bin/stack-orchestrator-server'" } });
});

test("lists what a host lacks instead of installing", async () => {
  vi.mocked(connectionApi.useServer).mockRejectedValue(new Error("command not found. Edit the server and choose Install the server on this host"));
  call.mockResolvedValue({ missing: ["Docker is not installed. Install Docker Engine."] });
  const user = await openPicker([ssh("1", "Dev", "dev")]);
  await user.click(await screen.findByRole("button", { name: "Connect to Dev" }));
  await user.click(await screen.findByRole("button", { name: "Edit Dev" }));
  await user.click(screen.getByRole("button", { name: "Install the server on this host" }));
  expect((await screen.findByText("Docker is not installed. Install Docker Engine.")).closest("[role=alert]")?.textContent).toContain("Nothing was installed");
});

test("a server whose plugin is running shows no need", async () => {
  await openPicker([ssh("1", "Dev", "dev")]);
  expect(await screen.findByRole("button", { name: "Connect to Dev" })).toBeTruthy();
  expect(screen.queryByText(/^Needs the/)).toBeNull();
});

test("a server whose plugin is not installed names it from the catalogue and installs it", async () => {
  vi.mocked(clientPluginApi.available).mockResolvedValue({ plugins: { ssh: [{ name: "SSH" }] } } as never);
  vi.mocked(clientPluginApi.installCompatible).mockResolvedValue();
  const user = await openPicker([ssh("1", "Dev", "dev")], []);
  expect(await screen.findByText("Needs the SSH plugin")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Connect to Dev" })).toBeNull();
  vi.mocked(clientPluginApi.list).mockResolvedValue([sshPlugin]);
  await user.click(screen.getByRole("button", { name: "Install SSH" }));
  expect(clientPluginApi.installCompatible).toHaveBeenCalledWith("ssh");
  expect(await screen.findByRole("button", { name: "Connect to Dev" })).toBeTruthy();
  expect(screen.queryByText("Needs the SSH plugin")).toBeNull();
});

test("a server whose plugin is disabled offers to enable it", async () => {
  vi.mocked(clientPluginApi.enable).mockResolvedValue();
  const user = await openPicker([ssh("1", "Dev", "dev")], [{ ...sshPlugin, name: "SSH", enabled: false }]);
  expect(await screen.findByText("Needs the SSH plugin")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Enable SSH" }));
  expect(clientPluginApi.enable).toHaveBeenCalledWith("ssh");
  expect(clientPluginApi.installCompatible).not.toHaveBeenCalled();
});

test.each([true, false])("offers an update before enabling an incompatible transport (enabled %s)", async (enabled) => {
  vi.mocked(clientPluginApi.installCompatible).mockResolvedValue();
  const user = await openPicker([ssh("1", "Dev", "dev")], [{ ...sshPlugin, name: "SSH", enabled, incompatible: ["desktopApi: plugin needs ^0.1.0, core provides 0.2.0"] }]);
  expect(await screen.findByText("Needs the SSH plugin")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update SSH" }));
  expect(clientPluginApi.installCompatible).toHaveBeenCalledWith("ssh");
});

test("says why the plugin could not be installed, and keeps the server", async () => {
  vi.mocked(clientPluginApi.installCompatible).mockRejectedValue(new Error("no version of the ssh plugin works with this app"));
  const user = await openPicker([ssh("1", "Dev", "dev")], []);
  await user.click(await screen.findByRole("button", { name: "Install ssh" }));
  expect((await screen.findByRole("alert")).textContent).toContain("Couldn’t install ssh");
  const details = screen.getByText("no version of the ssh plugin works with this app").closest("details");
  expect(details?.open).toBe(false);
  await user.click(screen.getByText("Technical details"));
  expect(details?.open).toBe(true);
  expect(screen.getByText("Dev")).toBeTruthy();
});

test("keeps a server form open when something outside the picker, such as a plugin's prompt, is used", async () => {
  const user = await openPicker([ssh("1", "Dev", "dev")]);
  await user.click(await screen.findByRole("button", { name: "Edit Dev" }));
  await user.type(screen.getByLabelText("SSH host"), ".example.com");
  await user.click(document.body);
  await user.keyboard("{Escape}");
  expect((screen.getByLabelText("SSH host") as HTMLInputElement).value).toBe("dev.example.com");

  // Leaving the form lets the picker close as usual.
  await user.click(screen.getByRole("button", { name: "Back" }));
  await user.click(document.body);
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("closes on Escape and returns focus to the trigger, but not while connecting", async () => {
  const connected = deferred<void>();
  vi.mocked(connectionApi.useServer).mockReturnValue(connected.promise);
  const user = await openPicker();
  expect(screen.getByRole("dialog", { name: "Servers" })).toBeTruthy();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Servers · This computer" }));

  await user.click(screen.getByRole("button", { name: "Servers · This computer" }));
  await user.click(await screen.findByRole("button", { name: "Connect to Dev" }));
  await user.keyboard("{Escape}");
  expect(screen.getByRole("status").textContent).toBe("Connecting to Dev…");
  await act(async () => connected.resolve());
  expect(screen.queryByRole("dialog")).toBeNull();
});
