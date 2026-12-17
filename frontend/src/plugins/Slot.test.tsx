// @vitest-environment jsdom
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { PluginInfo, PluginPlacement } from "@/lib/api";
import type { OverlayItem } from "@/sdk";
import { PlacementsContext, placementsOf } from "./placements";
import { Slot } from "./Slot";

// The hello test plugin's components, which the app would import from its chunks.
const components: Record<string, React.ComponentType<{ overlay: OverlayItem }>> = {
  Badge: ({ overlay }) => <span>Hello {overlay.id}</span>,
  Broken: () => {
    throw new Error("boom");
  },
  Archive: ({ overlay }) => <button type="button">Archive {overlay.id}</button>,
};
vi.mock("./loader", () => ({ pluginComponent: (p: { component: string }) => components[p.component] }));
const host = vi.hoisted(() => ({ kind: "desktop" }));
vi.mock("@/lib/host", () => ({
  get kind() {
    return host.kind;
  },
  capabilities: { editor: true, terminal: false, keychain: true, transports: true, nativeMenus: true },
}));

const placement = (p: Partial<PluginPlacement>): PluginPlacement => ({
  id: "badge", slot: "overlay.badges", component: "Badge", label: "Hello badge", description: "", order: null,
  display: "", columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "", ...p,
});

const plugin = (p: Partial<PluginInfo>): PluginInfo => ({
  id: "hello", name: "Hello", version: "0.1.0", description: "", enabled: true, state: "running", message: "",
  incompatible: [], canRollback: false, placements: [placement({})], tools: [], dependencies: { required: [], optional: [] },
  settings: null, features: [], ...p,
});

const overlay: OverlayItem = { id: "login", active: false, repos: [{ repo: "web", branch: "feat/login" }], annotations: {} };

function drawSlot(plugins: PluginInfo[], name: "overlay.badges" | "overlay.actions" = "overlay.badges") {
  return render(
    <PlacementsContext.Provider value={placementsOf(plugins)}>
      <Slot name={name} item={overlay} />
    </PlacementsContext.Provider>,
  );
}

it("draws the hello plugin's badge for an overlay in its plugin's container", async () => {
  drawSlot([plugin({})]);
  const badge = await screen.findByText("Hello login");
  expect(badge.closest("[data-plugin]")?.getAttribute("data-plugin")).toBe("hello");
});

it("shows a placement that throws as an inline error and keeps the others", async () => {
  // React logs the error the boundary catches.
  const logged = vi.spyOn(console, "error").mockImplementation(() => undefined);
  drawSlot([
    plugin({ placements: [placement({ id: "broken", component: "Broken", label: "Broken badge" }), placement({})] }),
  ]);
  expect((await screen.findByRole("alert")).textContent).toBe("Broken badge: boom");
  const badge = screen.getByText("Hello login");
  const broken = components.Broken;
  components.Broken = () => <span>Recovered badge</span>;
  try {
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Recovered badge")).toBeTruthy();
    expect(screen.getByText("Hello login")).toBe(badge);
  } finally {
    components.Broken = broken;
    logged.mockRestore();
  }
});

it("draws only placements of enabled, compatible plugins this host can show, by order then plugin", async () => {
  const { container } = drawSlot([
    plugin({ id: "zeta", placements: [placement({ order: 50 })] }),
    plugin({ id: "alpha" }),
    plugin({ id: "beta" }),
    plugin({ id: "off", enabled: false }),
    plugin({ id: "old", incompatible: ["needs core API ^2.0.0"] }),
    plugin({ id: "browser", placements: [placement({ hosts: ["web"] })] }),
    plugin({ id: "shell", placements: [placement({ requires: ["terminal"] })] }),
  ]);
  await screen.findAllByText("Hello login");
  const drawn = [...container.querySelectorAll("[data-plugin]")].map((el) => el.getAttribute("data-plugin"));
  expect(drawn).toEqual(["zeta", "alpha", "beta"]);
});

it("draws placements for the web host in the browser and leaves out those without web", () => {
  host.kind = "web";
  try {
    const placed = placementsOf([
      plugin({ id: "both", placements: [placement({ hosts: ["desktop", "web"] })] }),
      plugin({ id: "browser", placements: [placement({ hosts: ["web"] })] }),
      plugin({ id: "native", placements: [placement({ hosts: ["desktop"] })] }),
      plugin({ id: "any" }),
    ]);
    expect(placed.map((p) => p.plugin)).toEqual(["any", "both", "browser"]);
  } finally {
    host.kind = "desktop";
  }
});

it("draws this computer's plugins after the server's, and a plugin on both only once, from the server", () => {
  const placed = placementsOf(
    [plugin({ id: "shared", version: "2.0.0" }), plugin({ id: "off", enabled: false })],
    [plugin({ id: "shared" }), plugin({ id: "off" }), plugin({ id: "local" })],
  );
  expect(placed.map((p) => `${p.plugin} ${p.version}`)).toEqual(["local 0.1.0", "off 0.1.0", "shared 2.0.0"]);
});

it("puts menu placements in a ⋯ menu", async () => {
  drawSlot([plugin({ placements: [placement({ slot: "overlay.actions", component: "Archive", display: "menu" })] })], "overlay.actions");
  expect(screen.queryByText("Archive login")).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  const archive = await screen.findByRole("button", { name: "Archive login" });
  expect(within(archive.closest("[data-plugin]") as HTMLElement).getByText("Archive login")).toBeTruthy();
});
