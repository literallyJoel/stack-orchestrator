// @vitest-environment jsdom
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { PluginInfo } from "@/lib/api";
import { PlacementsContext, placementsOf } from "@/plugins/placements";
import { HandoffForm } from "../../../plugins/handoff/ui/src/HandoffForm.jsx";

// The form uses the real SDK's PluginSlot; the plugin's methods and the
// started job are played here.
const call = vi.hoisted(() => vi.fn());
vi.mock("@stack-orchestrator/ui-sdk", async (original) => ({ ...(await original<object>()), call, useJob: () => ({ lines: [] }) }));
vi.mock("@/lib/host", () => ({
  kind: "desktop",
  capabilities: { editor: true, terminal: true, keychain: true, transports: true, nativeMenus: true },
  onEvent: () => () => {},
}));

type FieldsProps = { repo: { name: string }; options: { note: string }; choice: { model: string }; onChange: (choice: unknown) => void };

// The provider plugin's fields, which the app would import from its chunk.
vi.mock("@/plugins/loader", () => ({
  pluginComponent: ({ plugin }: { plugin: string }) =>
    function Fields({ repo, options, choice, onChange }: FieldsProps) {
      return (
        <button type="button" onClick={() => onChange({ model: "picked" })}>
          {plugin} for {repo.name}: {options.note}, {choice.model}
        </button>
      );
    },
}));

const overview = {
  settings: { defaultProvider: "", backupProviders: [], runtimeMode: "auto", cliModels: {} },
  providers: [
    { id: "provider", name: "Provider", plugin: true, ready: true, note: "" },
    { id: "codex", name: "Codex", plugin: false, ready: true, note: "" },
  ],
  default: "provider",
  maxBackups: 2,
  modes: [
    { value: "supervised", label: "Supervised" },
    { value: "auto", label: "Auto" },
  ],
};

const plugin = (id: string): PluginInfo => ({
  id, name: id, version: "1.0.0", description: "", enabled: true, state: "running", message: "", incompatible: [],
  canRollback: false, tools: [], dependencies: { required: [], optional: [] }, settings: null, features: [],
  placements: [{ id: "fields", slot: "handoff.providerOptions", component: "Fields", label: "Fields", description: "",
    order: null, display: "", columns: 0, when: "", hosts: null, requires: null, category: "", page: "", icon: "", accent: "" }],
});

it("draws the chosen provider plugin's fields and starts with their choice and modes", async () => {
  call.mockImplementation((method: string) => {
    if (method === "handoff.Options") return Promise.resolve({ modes: [{ value: "supervised", label: "Supervised" }], choice: { model: "saved" }, note: "matched" });
    if (method === "handoff.Start") return Promise.resolve({ id: "job-1" });
    throw new Error(`unexpected call ${method}`);
  });
  const onStarted = vi.fn();
  render(
    <PlacementsContext.Provider value={placementsOf([plugin("provider"), plugin("other")])}>
      <HandoffForm repo={{ name: "web", path: "/repos/web" }} initialPrompt="Do it." label={(name: string) => `Run with ${name}`}
        overview={overview} onStarted={onStarted} />
    </PlacementsContext.Provider>,
  );

  const fields = await screen.findByRole("button", { name: "provider for web: matched, saved" });
  expect(screen.queryByRole("button", { name: /^other for web/ })).toBeNull();
  expect(call).toHaveBeenCalledWith("handoff.Options", "provider", "/repos/web");
  await userEvent.click(fields);
  await userEvent.click(screen.getByRole("button", { name: "Run with Provider" }));

  await waitFor(() => expect(onStarted).toHaveBeenCalledWith({ id: "job-1" }, "Provider"));
  const [, req] = call.mock.calls.find(([method]) => method === "handoff.Start")!;
  expect(req).toMatchObject({ provider: "provider", choice: { model: "picked" }, runtimeMode: "supervised" });
  expect(req.cliModel).toBeUndefined();
});

it("explains unavailable provider access and lets the user switch to an available agent", async () => {
  const providers = [
    { ...overview.providers[0], ready: false, note: "Read-only access" },
    overview.providers[1],
  ];
  render(
    <HandoffForm repo={{ name: "web", path: "/repos/web" }} initialPrompt="Do it." label={(name: string) => `Run with ${name}`}
      overview={{ ...overview, providers }} onStarted={vi.fn()} />,
  );
  expect(screen.getByText("Read-only access.")).toBeTruthy();
  expect(screen.queryByLabelText("Run mode")).toBeNull();
  expect(screen.getByRole("button", { name: "Run with Provider" }).matches(":disabled")).toBe(true);
  await userEvent.selectOptions(screen.getByRole("combobox"), "codex");
  expect(screen.getByLabelText("Run mode")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Run with Codex" }).matches(":disabled")).toBe(false);
});

it("keeps manual model entry available if suggestions fail and retries on focus", async () => {
  call.mockRejectedValueOnce(new Error("Offline")).mockResolvedValueOnce(["fast"]);
  render(
    <HandoffForm repo={{ name: "web", path: "/repos/web" }} initialPrompt="Run." label={(name: string) => `Run with ${name}`}
      overview={{ ...overview, default: "codex" }} onStarted={vi.fn()} />,
  );
  const model = screen.getByPlaceholderText<HTMLInputElement>("Agent default");
  await userEvent.type(model, "custom");
  expect(await screen.findByText(/Model suggestions unavailable/)).toBeTruthy();
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Run with Codex" }).disabled).toBe(false);
  await userEvent.tab();
  await userEvent.click(model);
  await waitFor(() => expect(model.list?.options[0]?.value).toBe("fast"));
  expect(model.value).toBe("custom");
  expect(screen.queryByText(/Model suggestions unavailable/)).toBeNull();
});
