// @vitest-environment jsdom
import { act, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { pluginApi, type PluginInfo, type PluginPlacement } from "@/lib/api";
import { useFeature, usePluginAvailable, type OverlayItem } from "@/sdk";
import { PlacementsContext, PluginsContext, useLivePlugins, usePluginPlacements } from "./placements";
import { Slot } from "./Slot";

// The git test plugin's badge, which says what the UI SDK's hooks report to it.
function Badge() {
  const assist = useFeature("agentAssist");
  const agents = usePluginAvailable("agents");
  return <span>Assist {assist ? "on" : "off"}, agents {agents ? "running" : "off"}</span>;
}
vi.mock("./loader", () => ({ pluginComponent: () => Badge }));
const events = vi.hoisted(() => ({ handlers: new Map<string, () => void>() }));
vi.mock("@/lib/host", () => ({
  kind: "desktop",
  capabilities: {},
  onEvent: (name: string, fn: () => void) => {
    events.handlers.set(name, fn);
    return () => events.handlers.delete(name);
  },
}));
vi.mock("@/lib/api", () => ({ pluginApi: { list: vi.fn() } }));

const placement = (p: Partial<PluginPlacement>): PluginPlacement => ({
  id: "badge", slot: "overlay.badges", component: "Badge", label: "Git badge", description: "", order: null,
  display: "", columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "", ...p,
});

// The git plugin, whose second badge belongs to agentAssist, and agents, which that feature needs.
const plugins = (agentsRunning: boolean): PluginInfo[] => [
  {
    id: "git", name: "Git", version: "0.1.0", description: "", enabled: true, state: "running", message: "",
    incompatible: [], canRollback: false, tools: [], dependencies: { required: [], optional: [{ id: "agents" }] }, settings: null,
    placements: [placement({}), placement({ id: "assist", label: "Assist badge", feature: "agentAssist" })],
    features: [{
      id: "agentAssist", label: "Help from agents", description: "", available: agentsRunning,
      missing: agentsRunning ? [] : [{ plugin: "agents", reason: "stopped" }],
    }],
  },
  {
    id: "agents", name: "Agents", version: "0.1.0", description: "", enabled: true, state: agentsRunning ? "running" : "stopped",
    message: "", incompatible: [], canRollback: false, placements: [], tools: [], dependencies: { required: [], optional: [] },
    settings: null, features: [],
  },
];

const overlay: OverlayItem = { id: "login", active: false, repos: [], annotations: {} };

function Badges() {
  const live = useLivePlugins();
  const { known, placements } = usePluginPlacements(live);
  return (
    <PluginsContext.Provider value={known}>
      <PlacementsContext.Provider value={placements}>
        <Slot name="overlay.badges" item={overlay} />
      </PlacementsContext.Provider>
    </PluginsContext.Provider>
  );
}

it("draws a placement only while its feature is on, and redraws as it turns on or off", async () => {
  vi.mocked(pluginApi.list).mockResolvedValue(plugins(false));
  render(<Badges />);
  expect(await screen.findByText("Assist off, agents off")).toBeTruthy();
  expect(screen.getAllByText(/^Assist/)).toHaveLength(1);

  // A newly installed plugin bundle has different placements. The loaded
  // bundle still gains its second badge as soon as agents starts.
  const updated = plugins(true);
  updated[0] = { ...updated[0], version: "0.2.0", placements: [] };
  vi.mocked(pluginApi.list).mockResolvedValue(updated);
  act(() => events.handlers.get("plugin.state")?.());
  expect(await screen.findAllByText("Assist on, agents running")).toHaveLength(2);

  vi.mocked(pluginApi.list).mockResolvedValue(plugins(false));
  act(() => events.handlers.get("plugin.state")?.());
  expect(await screen.findByText("Assist off, agents off")).toBeTruthy();
  expect(screen.getAllByText(/^Assist/)).toHaveLength(1);
});
