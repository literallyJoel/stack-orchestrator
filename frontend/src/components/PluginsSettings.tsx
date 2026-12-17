import { can, onEvent } from "@/lib/host";
import { createContext, useContext, useEffect, useState } from "react";
import { clientPluginApi, pluginApi, type PluginInfo } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { StatusBadge, type StatusTone } from "@/components/ui/status-badge";
import { Switch } from "@/components/ui/switch";
import { ChevronDown, SlidersHorizontal } from "lucide-react";
import { pluginsFor, type PluginTarget } from "@/lib/pluginTargets";
import { useRestarts } from "@/lib/restarts";
import { usePlacements } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";
import { NeedsNote, PluginNames } from "./PluginNames";
import { formFields, SettingsFields } from "./PluginSettingsForm";
import { ErrorBoundary } from "./ErrorBoundary";

const TONE = {
  amber: "border-amber-500/40 bg-amber-500/15 text-amber-700 dark:text-amber-400",
  blue: "border-sky-500/40 bg-sky-500/15 text-sky-700 dark:text-sky-400",
  neutral: "border-border bg-muted text-muted-foreground",
};

type Dependent = Awaited<ReturnType<typeof pluginApi.dependents>>[number];
type Tool = PluginInfo["tools"][number];
type Feature = PluginInfo["features"][number];

type Unmet = { required: string[]; optional: string[] };

type Pending = { kind: "enable"; unmet: Unmet } | { kind: "disable"; dependents: Dependent[] };

// Dependencies are server plugins, for a desktop part as for a server plugin.
const serverPlugins = pluginApi;

const logLines = 20;

const Group = createContext<PluginTarget>("server");

export function PluginsSettings() {
  return <PluginList plugins={useAsync(pluginApi.list)} />;
}

/** The plugins installed on this computer, whose desktop parts the app runs, and the catalogue's others to install. */
export function ClientPluginsSettings() {
  const plugins = useAsync(clientPluginApi.list);
  return (
    <Group.Provider value="client">
      <div className="grid gap-4">
        <AppUpdateNotice />
        <PluginList plugins={plugins} />
        {plugins.data && <AvailablePlugins installed={plugins.data} onInstalled={plugins.reload} />}
      </div>
    </Group.Provider>
  );
}

/** Warns before updating the app when its latest release would stop plugins on this computer from running. */
function AppUpdateNotice() {
  const update = useAsync(clientPluginApi.appUpdate);
  // A check that failed, such as offline, knows nothing to warn about.
  if (!update.data) return null;
  return (
    <div role="status" className={`grid gap-1.5 rounded-lg border p-4 text-sm ${TONE.amber}`}>
      <p className="font-bold">App {update.data.version} would stop these plugins from working</p>
      <ul className="grid gap-0.5" role="list">
        {(update.data.plugins ?? []).map((p) => (
          <li key={p.id}>{p.name}: {p.fix ? `update it to ${p.fix} before updating the app.` : "no version supports the new app yet, so wait before updating."}</li>
        ))}
      </ul>
    </div>
  );
}

function PluginList({ plugins }: { plugins: ReturnType<typeof useAsync<PluginInfo[]>> }) {
  const { reload } = plugins;
  useEffect(() => onEvent("plugin.state", reload), [reload]);

  if (plugins.error) return <p role="alert" className="text-sm text-destructive">{plugins.error}</p>;
  if (!plugins.data) return <p className="text-sm text-muted-foreground">Loading plugins…</p>;
  if (plugins.data.length === 0) return <p className="text-sm text-muted-foreground">No plugins installed.</p>;
  return (
    <PluginNames.Provider value={Object.fromEntries(plugins.data.map((p) => [p.id, p.name]))}>
    <ul className="grid gap-3" role="list">
      {plugins.data.map((plugin) => (
        <li key={plugin.id}>
          <ErrorBoundary fallback={(e) => <p role="alert" className="text-sm text-destructive">{plugin.name} could not be shown: {e.message}</p>}>
            <PluginCard plugin={plugin} onChanged={plugins.reload} />
          </ErrorBoundary>
        </li>
      ))}
    </ul>
    </PluginNames.Provider>
  );
}

/** The newest version of each catalogue plugin that is not installed, with an Install button. */
function AvailablePlugins({ installed, onInstalled }: { installed: PluginInfo[]; onInstalled: () => void }) {
  const catalogue = useAsync(clientPluginApi.available);
  const [installing, setInstalling] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  if (catalogue.error) return <p role="alert" className="text-sm text-destructive">The plugin catalogue could not be read: {catalogue.error}</p>;
  const offers = Object.entries(catalogue.data?.plugins ?? {})
    .filter(([id]) => !installed.some((p) => p.id === id))
    .map(([id, versions]) => ({ id, ...versions[versions.length - 1] }));
  if (offers.length === 0) return null;

  const install = async (id: string, version: string) => {
    setInstalling(id);
    setError(null);
    try {
      await clientPluginApi.install(id, version);
      onInstalled();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setInstalling(null);
    }
  };
  return (
    <div className="grid gap-2">
      <h3 className="text-sm font-bold">Available to install</h3>
      <ul className="grid gap-2" role="list">
        {offers.map((offer) => (
          <li key={offer.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-4">
            <div className="grid min-w-0 gap-0.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-bold [overflow-wrap:anywhere]">{offer.name}</span>
                <span className="text-xs text-muted-foreground">{offer.version}</span>
              </div>
              {offer.description && <p className="text-sm text-muted-foreground">{offer.description}</p>}
            </div>
            <Button size="sm" variant="outline" disabled={installing !== null} onClick={() => void install(offer.id, offer.version)}>
              {installing === offer.id ? "Installing…" : `Install ${offer.name}`}
            </Button>
          </li>
        ))}
      </ul>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </div>
  );
}

function stateOf(p: PluginInfo): { label: string; tone?: StatusTone } {
  if (p.incompatible.length > 0) return { label: "Incompatible", tone: "warning" };
  if (!p.enabled) return { label: "Disabled" };
  if (p.state === "stopped" && p.message) return { label: "Paused", tone: "warning" };
  if (p.state === "crashed") return { label: "Crashed", tone: "destructive" };
  if (p.state === "running") return { label: "Running", tone: "positive" };
  return { label: "Starting", tone: "neutral" };
}

function PluginCard({ plugin, onChanged }: { plugin: PluginInfo; onChanged: () => void }) {
  const group = useContext(Group);
  const pluginApi = pluginsFor(group);
  const restarts = useRestarts();
  // A plugin's own settings panel replaces the generic form in its card.
  const panels = usePlacements("settings.section").filter((p) => p.plugin === plugin.id && p.category === "plugin");
  const fields = formFields(plugin, group);
  const hasSettings = can("PluginService.SetSettings") && (panels.length > 0 || fields.length > 0);
  const [pending, setPending] = useState<Pending | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const state = stateOf(plugin);

  const toggle = async (on: boolean, confirmed = false) => {
    setBusy(true);
    setError(null);
    try {
      if (!confirmed && on) {
        const unmet = await unmetDependencies(plugin);
        if (plugin.tools.length || unmet.required.length || unmet.optional.length) {
          setPending({ kind: "enable", unmet });
          return;
        }
      } else if (!confirmed) {
        const dependents = await pluginApi.dependents(plugin.id);
        if (dependents.length) {
          setPending({ kind: "disable", dependents });
          return;
        }
      }
      if (on) await pluginApi.enable(plugin.id);
      else await pluginApi.disable(plugin.id);
      // Turning the plugin off or on restarts it; its UI changes when the app next loads it.
      restarts.forget({ kind: "plugin", group, plugin: plugin.id, name: plugin.name });
      if (plugin.placements.length > 0) restarts.add({ kind: "app", plugin: plugin.id, name: plugin.name });
      onChanged();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const confirm = () => {
    if (!pending) return;
    void toggle(pending.kind === "enable", true);
    setPending(null);
  };

  return (
    <article className="grid gap-3 rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="grid min-w-0 gap-0.5">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-bold [overflow-wrap:anywhere]">{plugin.name}</h3>
            <span className="text-xs text-muted-foreground">{plugin.version}</span>
            <StatusBadge tone={state.tone}>{state.label}</StatusBadge>
          </div>
          {plugin.description && <p className="text-sm text-muted-foreground">{plugin.description}</p>}
        </div>
        {can(plugin.enabled ? "PluginService.Disable" : "PluginService.Enable") && (
          <Switch
            checked={plugin.enabled}
            disabled={busy || plugin.incompatible.length > 0}
            aria-label={`Enable ${plugin.name}`}
            onCheckedChange={(on) => void toggle(on)}
          />
        )}
      </div>

      {plugin.incompatible.length > 0 && (
        <ul className="list-disc pl-5 text-sm text-muted-foreground">
          {plugin.incompatible.map((reason) => <li key={reason}>{reason}</li>)}
        </ul>
      )}
      {plugin.features.length > 0 && <FeatureList features={plugin.features} onChanged={onChanged} />}
      {plugin.enabled && plugin.state === "stopped" && plugin.message && <p role="status">{plugin.message}</p>}
      {plugin.enabled && plugin.state === "crashed" && <Crash id={plugin.id} message={plugin.message} />}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {hasSettings && (
        <Collapsible className="plugin-settings">
          <CollapsibleTrigger className="plugin-settings-trigger">
            <SlidersHorizontal size={14} aria-hidden="true" />
            Settings
            <ChevronDown size={14} aria-hidden="true" className="plugin-settings-caret" />
          </CollapsibleTrigger>
          <CollapsibleContent className="plugin-settings-content">
            {panels.length > 0
              ? panels.map((p) => <Placement key={p.id} placement={p} props={{}} />)
              : <SettingsFields group={group} plugin={plugin} fields={fields} />}
          </CollapsibleContent>
        </Collapsible>
      )}

      <Dialog open={pending !== null} onOpenChange={(open) => !open && setPending(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{pending?.kind === "disable" ? `Disable ${plugin.name}?` : `Enable ${plugin.name}?`}</DialogTitle>
            <DialogDescription>
              {pending?.kind === "disable" ? "These stop working in other plugins." : "This is what the plugin brings with it."}
            </DialogDescription>
          </DialogHeader>
          {pending?.kind === "disable" ? <DependentList dependents={pending.dependents} /> : pending && <EnablePreview plugin={plugin} unmet={pending.unmet} />}
          <DialogFooter>
            <Button variant="outline" onClick={() => setPending(null)}>Cancel</Button>
            <Button variant={pending?.kind === "disable" ? "destructive" : "default"} onClick={confirm}>
              {pending?.kind === "disable" ? "Disable" : "Enable"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </article>
  );
}

function Crash({ id, message }: { id: string; message: string }) {
  const pluginApi = pluginsFor(useContext(Group));
  const logs = useAsync(() => pluginApi.logs(id, logLines));
  return (
    <div className="grid gap-2">
      <p role="alert" className="text-sm text-destructive">{message}</p>
      {logs.data && logs.data.length > 0 && (
        <pre aria-label="Last log lines" className="max-h-48 overflow-auto rounded-md border bg-muted p-2 text-xs">{logs.data.join("\n")}</pre>
      )}
    </div>
  );
}

function DependentList({ dependents }: { dependents: Dependent[] }) {
  return (
    <ul className="grid gap-2 text-sm">
      {dependents.map((d) => (
        <li key={d.plugin}>
          <span className="font-bold">{d.plugin}</span>
          {d.required && " stops running. "}
          {d.contributions.length > 0 && <span className="text-muted-foreground">Loses {d.contributions.join(", ")}.</span>}
        </li>
      ))}
    </ul>
  );
}

/** The plugin's dependencies that are not enabled on the server yet. */
async function unmetDependencies(plugin: PluginInfo): Promise<Unmet> {
  const required = plugin.dependencies.required.map((d) => d.id);
  const optional = plugin.dependencies.optional.map((d) => d.id);
  if (required.length === 0 && optional.length === 0) return { required, optional };
  const enabled = new Set((await serverPlugins.list()).filter((p) => p.enabled).map((p) => p.id));
  return { required: required.filter((id) => !enabled.has(id)), optional: optional.filter((id) => !enabled.has(id)) };
}

/** The plugin's features, each on or off, and for one that is off what it needs, with a way to turn that on where there is one. */
function FeatureList({ features, onChanged }: { features: Feature[]; onChanged: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // What a feature needs is on the server, for a plugin on this computer as for the server's.
  const fix = async (change: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    try {
      await change();
      onChanged();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const install = async (id: string) => {
    const versions = (await serverPlugins.available()).plugins?.[id] ?? [];
    if (versions.length === 0) throw new Error(`${id} is not in the plugin catalogue.`);
    await serverPlugins.install(id, versions[versions.length - 1].version);
  };
  return (
    <div className="grid gap-1.5">
      <h4 className="text-sm font-bold">Features</h4>
      <ul className="grid gap-1.5 text-sm" role="list">
        {features.map((f) => (
          <li key={f.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span>{f.label}</span>
            <StatusBadge tone={f.available ? "positive" : undefined}>{f.available ? "On" : "Off"}</StatusBadge>
            {f.missing.map((m) => (
              <span key={m.plugin} className="flex items-center gap-2 text-muted-foreground">
                <NeedsNote plugins={[m.plugin]} reason={m.reason} />
                {m.reason === "disabled" && can("PluginService.Enable") && (
                  <Button size="xs" variant="outline" disabled={busy} onClick={() => void fix(() => serverPlugins.enable(m.plugin))}>Enable</Button>
                )}
                {m.reason === "not installed" && can("PluginService.Install") && (
                  <Button size="xs" variant="outline" disabled={busy} onClick={() => void fix(() => install(m.plugin))}>Install</Button>
                )}
              </span>
            ))}
          </li>
        ))}
      </ul>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </div>
  );
}

function EnablePreview({ plugin, unmet: { required, optional } }: { plugin: PluginInfo; unmet: Unmet }) {
  return (
    <div className="grid gap-3 text-sm">
      {plugin.tools.length > 0 && (
        <div className="grid gap-1.5">
          <h4 className="font-bold">Agent tools</h4>
          <ul className="divide-y overflow-hidden rounded-md border">
            {plugin.tools.map((tool) => <ToolRow key={tool.name} tool={tool} />)}
          </ul>
        </div>
      )}
      {required.length > 0 && <p>Needs {required.join(", ")} to be enabled.</p>}
      {optional.length > 0 && <p className="text-muted-foreground">Does more with {optional.join(", ")}, if enabled.</p>}
    </div>
  );
}

// Matches the tiers and Ask first default of the core tools in the agent settings.
function ToolRow({ tool }: { tool: Tool }) {
  return (
    <li className="flex items-center justify-between gap-3 px-3 py-2">
      <div className="grid min-w-0 gap-0.5">
        <span className="font-mono text-xs">{tool.name}</span>
        <span className="text-xs text-muted-foreground">{tool.description}</span>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {tool.badge === "interrupting" && <Badge className={TONE.amber}>Interrupts your work</Badge>}
        {tool.badge === "reversible" && <Badge className={TONE.blue}>Changes state</Badge>}
        {tool.askFirst && <Badge className={TONE.neutral}>Ask first</Badge>}
      </div>
    </li>
  );
}
