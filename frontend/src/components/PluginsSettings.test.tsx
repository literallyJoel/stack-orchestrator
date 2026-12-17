// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { asAdmin } from "@/test/permissions";

asAdmin();

vi.mock("@/lib/api", () => ({
  pluginApi: {
    list: vi.fn(),
    enable: vi.fn(),
    disable: vi.fn(),
    restart: vi.fn(),
    dependents: vi.fn(),
    logs: vi.fn(),
    settings: vi.fn(),
    setSettings: vi.fn(),
    available: vi.fn(),
    install: vi.fn(),
  },
  clientPluginApi: {
    list: vi.fn(),
    enable: vi.fn(),
    disable: vi.fn(),
    restart: vi.fn(),
    dependents: vi.fn(),
    logs: vi.fn(),
    settings: vi.fn(),
    setSettings: vi.fn(),
    available: vi.fn(),
    install: vi.fn(),
    appUpdate: vi.fn(),
  },
}));

import { clientPluginApi, pluginApi, type PluginInfo } from "@/lib/api";
import { ClientPluginsSettings, PluginsSettings } from "./PluginsSettings";
import { RestartReminder } from "./RestartReminder";
import { RestartsProvider } from "@/lib/restarts";

const plugin = (over: Partial<PluginInfo> = {}): PluginInfo => ({
  id: "hello", name: "Hello", version: "1.2.0", description: "Says hello.", enabled: false, state: "stopped" as PluginInfo["state"],
  message: "", incompatible: [], canRollback: false, placements: [], tools: [], dependencies: { required: [], optional: [] },
  settings: null, features: [], ...over,
});

const show = async (...plugins: PluginInfo[]) => {
  vi.mocked(pluginApi.list).mockResolvedValue(plugins);
  render(<RestartsProvider><PluginsSettings /><RestartReminder /></RestartsProvider>);
  await screen.findByText(plugins[0].name);
};
const toggle = (name: string) => screen.getByRole("switch", { name: `Enable ${name}` });

describe("PluginsSettings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    vi.mocked(pluginApi.enable).mockResolvedValue();
    vi.mocked(pluginApi.disable).mockResolvedValue();
    vi.mocked(pluginApi.dependents).mockResolvedValue([]);
    vi.mocked(pluginApi.settings).mockResolvedValue({});
    vi.mocked(pluginApi.logs).mockResolvedValue([]);
  });

  it("offers server-only credentials only in the server installation", async () => {
    const dual = plugin({ settings: { properties: {
      token: { type: "string", title: "Auth key", writeOnly: true, target: "server" },
    } } });
    vi.mocked(clientPluginApi.list).mockResolvedValue([dual]);
    vi.mocked(clientPluginApi.available).mockResolvedValue({ plugins: {} });
    vi.mocked(clientPluginApi.appUpdate).mockResolvedValue(null);
    const client = render(<RestartsProvider><ClientPluginsSettings /></RestartsProvider>);
    await screen.findByText("Hello");
    expect(screen.queryByRole("button", { name: "Settings" })).toBeNull();
    client.unmount();

    await show(dual);
    await userEvent.setup().click(screen.getByRole("button", { name: "Settings" }));
    expect(await screen.findByLabelText("Auth key")).toBeTruthy();
  });

  it("explains a dependency pause and lets the user opt out of resuming", async () => {
    await show(plugin({ enabled: true, message: "waiting for agents to run on the server" }));
    expect(screen.getByText("Paused")).toBeTruthy();
    expect(screen.getByText(/waiting for agents/)).toBeTruthy();
    await userEvent.click(toggle("Hello"));
    expect(pluginApi.disable).toHaveBeenCalledWith("hello");
  });

  it("shows each plugin's name, version and whether it is on", async () => {
    await show(
      plugin({ enabled: true, state: "running" as PluginInfo["state"] }),
      plugin({ id: "other", name: "Other", version: "0.3.0" }),
    );
    expect(screen.getByText("1.2.0")).toBeTruthy();
    expect(screen.getByText("Running")).toBeTruthy();
    expect(screen.getByText("Disabled")).toBeTruthy();
    expect(toggle("Hello").getAttribute("aria-checked")).toBe("true");
    expect(toggle("Other").getAttribute("aria-checked")).toBe("false");
  });

  it("explains why a plugin is incompatible and does not let it be enabled", async () => {
    await show(plugin({ incompatible: ["needs core API ^9.0.0"] }));
    expect(screen.getByText("Incompatible")).toBeTruthy();
    expect(screen.getByText("needs core API ^9.0.0")).toBeTruthy();
    expect(toggle("Hello").hasAttribute("data-disabled")).toBe(true);
  });

  it("shows why a plugin crashed with its last log lines", async () => {
    vi.mocked(pluginApi.logs).mockResolvedValue(["starting", "panic: boom"]);
    await show(plugin({ enabled: true, state: "crashed" as PluginInfo["state"], message: "exited with status 2" }));
    expect(screen.getByText("Crashed")).toBeTruthy();
    expect(screen.getByText("exited with status 2")).toBeTruthy();
    expect((await screen.findByLabelText("Last log lines")).textContent).toBe("starting\npanic: boom");
  });

  it("lists each feature as on or off, with what one that is off needs and a way to get it", async () => {
    const user = userEvent.setup();
    const needs = (plugin: string, reason: string) => [{ plugin, reason }];
    await show(
      plugin({
        enabled: true,
        state: "running" as PluginInfo["state"],
        features: [
          { id: "status", label: "Status badges", description: "", available: true, missing: [] },
          { id: "pullRequests", label: "Pull requests", description: "", available: false, missing: needs("forge", "disabled") },
          { id: "agentAssist", label: "Help from agents", description: "", available: false, missing: needs("agents", "not installed") },
        ],
      }),
      plugin({ id: "forge", name: "Forge" }),
    );
    const row = (label: string) => within(screen.getByText(label).closest("li") as HTMLElement);
    expect(row("Status badges").getByText("On")).toBeTruthy();
    expect(row("Pull requests").getByText("Off")).toBeTruthy();
    expect(row("Pull requests").getByText("Needs Forge (disabled)")).toBeTruthy();
    expect(row("Help from agents").getByText("Needs agents (not installed)")).toBeTruthy();

    await user.click(row("Pull requests").getByRole("button", { name: "Enable" }));
    expect(pluginApi.enable).toHaveBeenCalledWith("forge");

    vi.mocked(pluginApi.available).mockResolvedValue({ plugins: { agents: [{ version: "0.1.0" }, { version: "0.2.0" }] } } as never);
    vi.mocked(pluginApi.install).mockResolvedValue();
    await user.click(row("Help from agents").getByRole("button", { name: "Install" }));
    expect(pluginApi.install).toHaveBeenCalledWith("agents", "0.2.0");
  });

  it("enables a plugin with nothing to review straight away", async () => {
    const user = userEvent.setup();
    await show(plugin());
    await user.click(toggle("Hello"));
    expect(pluginApi.enable).toHaveBeenCalledWith("hello");
  });

  it("previews tools, their badges and dependencies, and enables only on confirm", async () => {
    const user = userEvent.setup();
    await show(plugin({
      tools: [
        { name: "hello.look", description: "Looks around.", badge: "read", askFirst: false },
        { name: "hello.nudge", description: "Nudges.", badge: "reversible", askFirst: false },
        { name: "hello.stop", description: "Stops work.", badge: "interrupting", askFirst: true },
      ],
      dependencies: { required: [{ id: "base" }], optional: [{ id: "extra" }] },
    }));
    await user.click(toggle("Hello"));

    const dialog = await screen.findByRole("dialog");
    const row = (tool: string) => within(screen.getByText(tool).closest("li") as HTMLElement);
    expect(row("hello.look").queryByText(/Changes state|Interrupts|Ask first/)).toBeNull();
    expect(row("hello.nudge").getByText("Changes state")).toBeTruthy();
    expect(row("hello.stop").getByText("Interrupts your work")).toBeTruthy();
    expect(row("hello.stop").getByText("Ask first")).toBeTruthy();
    expect(within(dialog).getByText(/Needs base/)).toBeTruthy();
    expect(within(dialog).getByText(/extra/)).toBeTruthy();
    expect(pluginApi.enable).not.toHaveBeenCalled();

    await user.click(within(dialog).getByRole("button", { name: "Enable" }));
    expect(pluginApi.enable).toHaveBeenCalledWith("hello");
  });

  it("leaves out dependencies that are already enabled, and asks nothing when none are left", async () => {
    const user = userEvent.setup();
    await show(
      plugin({ dependencies: { required: [{ id: "base" }], optional: [{ id: "extra" }] } }),
      plugin({ id: "base", name: "Base", enabled: true }),
      plugin({ id: "extra", name: "Extra", enabled: true }),
    );
    await user.click(toggle("Hello"));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(pluginApi.enable).toHaveBeenCalledWith("hello");
  });

  it("names only the dependencies still to enable", async () => {
    const user = userEvent.setup();
    await show(
      plugin({ dependencies: { required: [{ id: "base" }, { id: "core" }], optional: [{ id: "extra" }] } }),
      plugin({ id: "base", name: "Base", enabled: true }),
    );
    await user.click(toggle("Hello"));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Needs core to be enabled.")).toBeTruthy();
    expect(within(dialog).getByText(/Does more with extra/)).toBeTruthy();
  });

  it("warns what stops working in other plugins before disabling, and keeps the plugin if cancelled", async () => {
    const user = userEvent.setup();
    vi.mocked(pluginApi.dependents).mockResolvedValue([
      { plugin: "needy", required: true, contributions: ["hello.point"] },
      { plugin: "casual", required: false, contributions: ["settings.section"] },
    ]);
    await show(plugin({ enabled: true, state: "running" as PluginInfo["state"] }));
    await user.click(toggle("Hello"));

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/needy/).closest("li")?.textContent).toContain("stops running");
    expect(within(dialog).getByText(/hello\.point/)).toBeTruthy();
    expect(within(dialog).getByText(/casual/).closest("li")?.textContent).not.toContain("stops running");

    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(pluginApi.disable).not.toHaveBeenCalled();

    await user.click(toggle("Hello"));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Disable" }));
    expect(pluginApi.disable).toHaveBeenCalledWith("hello");
  });

  it("asks for a restart after changing a plugin that has UI, but not one that has none", async () => {
    const user = userEvent.setup();
    const withUI = plugin({ placements: [{ id: "badge", slot: "overlay.badges", component: "badge", label: "Badge" }] as PluginInfo["placements"] });
    await show(withUI, plugin({ id: "quiet", name: "Quiet" }));
    expect(screen.queryByText("Restart to apply")).toBeNull();

    await user.click(toggle("Quiet"));
    expect(screen.queryByText("Restart to apply")).toBeNull();

    await user.click(toggle("Hello"));
    expect(await screen.findByText("Restart to apply")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Restart app" })).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Dismiss the restart reminder" }));
    expect(screen.queryByText("Restart to apply")).toBeNull();
  });

  it("shows the error when a change fails", async () => {
    const user = userEvent.setup();
    vi.mocked(pluginApi.enable).mockRejectedValue(new Error("no space left"));
    await show(plugin());
    await user.click(toggle("Hello"));
    expect((await screen.findByRole("alert")).textContent).toContain("no space left");
  });

  describe("settings form", () => {
    const schema = {
      type: "object",
      properties: {
        url: { type: "string", title: "Server URL", description: "Where it lives." },
        token: { type: "string", title: "Token", writeOnly: true },
        mode: { type: "string", title: "Mode", enum: ["fast", "slow"] },
        retries: { type: "integer", title: "Retries" },
        verbose: { type: "boolean", title: "Verbose" },
        nested: { type: "object", title: "Nested" },
      },
    };

    const open = () => userEvent.click(screen.getByRole("button", { name: "Settings" }));

    it("keeps the settings folded away until asked for", async () => {
      await show(plugin({ settings: schema }));
      expect(screen.queryByLabelText("Server URL")).toBeNull();
      await open();
      expect(await screen.findByLabelText("Server URL")).toBeTruthy();
    });

    it("draws the fields the schema describes, with the secret as a password, and leaves out the rest", async () => {
      vi.mocked(pluginApi.settings).mockResolvedValue({ url: "http://x", token: "[hidden]", mode: "slow", retries: 3, verbose: true });
      await show(plugin({ enabled: true, state: "running" as PluginInfo["state"], settings: schema }));
      await open();

      expect((await screen.findByLabelText("Server URL") as HTMLInputElement).value).toBe("http://x");
      expect(screen.getByText("Where it lives.")).toBeTruthy();
      const token = screen.getByLabelText("Token") as HTMLInputElement;
      expect(token.type).toBe("password");
      expect(token.value).toBe("");
      expect(token.placeholder).toBe("Stored. Type to replace it.");
      expect((screen.getByLabelText("Mode") as HTMLSelectElement).value).toBe("slow");
      expect((screen.getByLabelText("Retries") as HTMLInputElement).value).toBe("3");
      expect(screen.getByRole("switch", { name: "Verbose" }).getAttribute("aria-checked")).toBe("true");
      expect(screen.queryByText("Nested")).toBeNull();
    });

    it("sends an untouched secret back as [hidden] and a changed value as typed", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ url: "http://x", token: "[hidden]" });
      vi.mocked(pluginApi.setSettings).mockResolvedValue();
      await show(plugin({ enabled: true, state: "running" as PluginInfo["state"], settings: schema }));
      await open();
      expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);

      const url = await screen.findByLabelText("Server URL");
      await user.clear(url);
      await user.type(url, "http://y");
      await user.click(screen.getByRole("button", { name: "Save" }));

      expect(pluginApi.setSettings).toHaveBeenCalledWith("hello", { url: "http://y", token: "[hidden]" });
      expect(await screen.findByText("Saved")).toBeTruthy();
    });

    it("clears a stored key only when explicitly requested and saved", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ token: "[hidden]" });
      vi.mocked(pluginApi.setSettings).mockResolvedValue();
      await show(plugin({ settings: schema }));
      await open();
      const token = await screen.findByLabelText("Token");
      await user.type(token, "incomplete");
      await user.clear(token);
      const save = screen.getByRole<HTMLButtonElement>("button", { name: "Save" });
      expect(save.disabled).toBe(true);
      const clear = screen.getByRole("button", { name: "Clear Token" });
      await user.click(clear);
      await user.click(screen.getByRole("button", { name: "Undo clearing Token" }));
      expect(save.disabled).toBe(true);
      await user.click(clear);
      await user.click(save);
      expect(pluginApi.setSettings).toHaveBeenCalledWith("hello", { token: "" });
    });

    it("replaces a stored secret with what is typed", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ token: "[hidden]" });
      vi.mocked(pluginApi.setSettings).mockResolvedValue();
      await show(plugin({ enabled: true, state: "running" as PluginInfo["state"], settings: schema }));
      await open();

      await user.type(await screen.findByLabelText("Token"), "s3cret");
      await user.click(screen.getByRole("button", { name: "Save" }));

      expect(pluginApi.setSettings).toHaveBeenCalledWith("hello", { token: "s3cret" });
    });

    it("shows the reason when the plugin rejects the settings", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.setSettings).mockRejectedValue(new Error("retries must be at least 1"));
      await show(plugin({ enabled: true, state: "running" as PluginInfo["state"], settings: schema }));
      await open();
      await user.type(await screen.findByLabelText("Retries"), "0");
      await user.click(screen.getByRole("button", { name: "Save" }));
      expect((await screen.findByRole("alert")).textContent).toContain("retries must be at least 1");
    });

    const web = {
      type: "object",
      properties: {
        port: { type: "integer", title: "Port", group: "Serving", restart: "plugin" },
        proxy: { type: "boolean", title: "Use a proxy", group: "Proxy", restart: "plugin" },
        hostname: { type: "string", title: "Proxy hostname", group: "Proxy", when: "proxy" },
        admins: { type: "array", items: { type: "string" }, title: "Admins", group: "Access" },
      },
    };

    it("shows what a field needs in its place while its feature is off", async () => {
      await show(plugin({
        settings: { type: "object", properties: { ...schema.properties, model: { type: "string", title: "Model", feature: "agentAssist" } } },
        features: [{ id: "agentAssist", label: "Help from agents", description: "", available: false, missing: [{ plugin: "agents", reason: "stopped" }] }],
      }));
      await open();
      expect(await screen.findByLabelText("Server URL")).toBeTruthy();
      expect(screen.queryByLabelText("Model")).toBeNull();
      expect(within(screen.getByText("Model").closest("p") as HTMLElement).getByText("Needs agents")).toBeTruthy();
    });

    it("lists fields under their groups and shows a field only while its switch is on", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ port: 7480, proxy: false, admins: [] });
      await show(plugin({ settings: web }));
      await open();

      for (const group of ["Serving", "Proxy", "Access"]) expect(await screen.findByText(group)).toBeTruthy();
      expect(screen.queryByLabelText("Proxy hostname")).toBeNull();
      await user.click(screen.getByRole("switch", { name: "Use a proxy" }));
      expect(screen.getByLabelText("Proxy hostname")).toBeTruthy();
    });

    it("edits a list as chips", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ admins: ["owner"] });
      vi.mocked(pluginApi.setSettings).mockResolvedValue();
      await show(plugin({ settings: web }));
      await open();

      await user.type(await screen.findByLabelText("Admins"), "ana, bo{Enter}");
      await user.click(screen.getByRole("button", { name: "Remove owner" }));
      await user.click(screen.getByRole("button", { name: "Save" }));
      expect(pluginApi.setSettings).toHaveBeenCalledWith("hello", { admins: ["ana", "bo"] });
    });

    it("counts a name typed but not added as a change, which Save adds and Discard clears", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ admins: ["owner"] });
      vi.mocked(pluginApi.setSettings).mockClear().mockResolvedValue();
      await show(plugin({ settings: web }));
      await open();

      const admins = await screen.findByLabelText("Admins");
      await user.type(admins, "ana");
      expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(false);
      await user.click(screen.getByRole("button", { name: "Discard" }));
      expect((screen.getByLabelText("Admins") as HTMLInputElement).value).toBe("");
      expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);

      await user.type(screen.getByLabelText("Admins"), "bo");
      await user.click(screen.getByRole("button", { name: "Save" }));
      expect(pluginApi.setSettings).toHaveBeenCalledWith("hello", { admins: ["owner", "bo"] });
    });

    it("reminds the user to restart a running plugin after a change that needs it, and restarts it", async () => {
      const user = userEvent.setup();
      vi.mocked(pluginApi.settings).mockResolvedValue({ port: 7480, admins: [] });
      vi.mocked(pluginApi.setSettings).mockResolvedValue();
      vi.mocked(pluginApi.restart).mockResolvedValue();
      await show(plugin({ enabled: true, state: "running" as PluginInfo["state"], settings: web }));
      await open();

      await user.type(await screen.findByLabelText("Admins"), "ana{Enter}");
      await user.click(screen.getByRole("button", { name: "Save" }));
      await screen.findByText("Saved");
      expect(screen.queryByText("Restart to apply")).toBeNull();

      const port = screen.getByLabelText("Port");
      await user.clear(port);
      await user.type(port, "8080");
      await user.click(screen.getByRole("button", { name: "Save" }));
      expect(await screen.findByText("Restart to apply")).toBeTruthy();
      await user.click(screen.getByRole("button", { name: "Restart" }));
      expect(pluginApi.restart).toHaveBeenCalledWith("hello");
      expect(screen.queryByText("Restart to apply")).toBeNull();
    });
  });

  describe("this computer", () => {
    type Version = Awaited<ReturnType<typeof clientPluginApi.available>>["plugins"][string][number];
    const version = (over: Partial<Version>): Version => ({
      version: "0.1.0", name: "Hello", description: "", contracts: { protocol: "^0.1.0", coreApi: "", uiSdk: "", desktopApi: "" },
      chunks: "", desktop: true, archives: {}, ...over,
    });

    beforeEach(() => {
      vi.mocked(clientPluginApi.list).mockResolvedValue([plugin()]);
      vi.mocked(clientPluginApi.available).mockResolvedValue({ plugins: {} });
      vi.mocked(clientPluginApi.enable).mockResolvedValue();
      vi.mocked(clientPluginApi.appUpdate).mockResolvedValue(null);
    });

    it("warns which plugins the latest app release would stop, and what fixes each", async () => {
      vi.mocked(clientPluginApi.appUpdate).mockResolvedValue({
        version: "0.4.0", desktopApi: "0.2.0",
        plugins: [{ id: "ssh", name: "SSH", fix: "0.3.0" }, { id: "hello", name: "Hello", fix: "" }],
      });
      render(<ClientPluginsSettings />);
      const warning = within(await screen.findByRole("status"));
      expect(warning.getByText("App 0.4.0 would stop these plugins from working")).toBeTruthy();
      expect(warning.getByText("SSH: update it to 0.3.0 before updating the app.")).toBeTruthy();
      expect(warning.getByText("Hello: no version supports the new app yet, so wait before updating.")).toBeTruthy();
    });

    it("shows no warning when the app update keeps every plugin running", async () => {
      render(<ClientPluginsSettings />);
      await screen.findByText("Hello");
      expect(screen.queryByRole("status")).toBeNull();
    });

    it("changes this computer's plugins through its own service", async () => {
      const user = userEvent.setup();
      render(<ClientPluginsSettings />);
      await user.click(await screen.findByRole("switch", { name: "Enable Hello" }));
      expect(clientPluginApi.enable).toHaveBeenCalledWith("hello");
      expect(pluginApi.enable).not.toHaveBeenCalled();
    });

    it("offers the newest version of each plugin not yet installed, and installs it", async () => {
      const user = userEvent.setup();
      vi.mocked(clientPluginApi.available).mockResolvedValue({ plugins: {
        hello: [version({})],
        ssh: [version({ name: "SSH" }), version({ name: "SSH", version: "0.2.0", description: "Reach servers over SSH." })],
      } });
      vi.mocked(clientPluginApi.install).mockResolvedValue();
      render(<ClientPluginsSettings />);

      const install = await screen.findByRole("button", { name: "Install SSH" });
      expect(screen.getByText("Reach servers over SSH.")).toBeTruthy();
      expect(screen.queryByRole("button", { name: "Install Hello" })).toBeNull();
      await user.click(install);
      expect(clientPluginApi.install).toHaveBeenCalledWith("ssh", "0.2.0");
      expect(clientPluginApi.list).toHaveBeenCalledTimes(2);
    });
  });
});
