import { can, onEvent } from "@/lib/host";
import { createContext, useContext, useEffect, useId, useState } from "react";
import { clientPluginApi, pluginApi, type PluginInfo } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { StatusBadge, type StatusTone } from "@/components/ui/status-badge";
import { Switch } from "@/components/ui/switch";
import { ChevronDown, RotateCw, SlidersHorizontal } from "lucide-react";
import { pluginsFor, type PluginTarget } from "@/lib/pluginTargets";
import { useRestarts } from "@/lib/restarts";
import { usePlacements } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";
import { ErrorBoundary } from "./ErrorBoundary";
import { ListInput } from "./ListInput";
import { Select } from "./Select";

const TONE = {
  amber: "border-amber-500/40 bg-amber-500/15 text-amber-700 dark:text-amber-400",
  blue: "border-sky-500/40 bg-sky-500/15 text-sky-700 dark:text-sky-400",
  neutral: "border-border bg-muted text-muted-foreground",
};

type Dependent = Awaited<ReturnType<typeof pluginApi.dependents>>[number];
type Tool = PluginInfo["tools"][number];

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
    <ul className="grid gap-3" role="list">
      {plugins.data.map((plugin) => (
        <li key={plugin.id}>
          <ErrorBoundary fallback={(e) => <p role="alert" className="text-sm text-destructive">{plugin.name} could not be shown: {e.message}</p>}>
            <PluginCard plugin={plugin} onChanged={plugins.reload} />
          </ErrorBoundary>
        </li>
      ))}
    </ul>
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
              : <SettingsFields plugin={plugin} fields={fields} />}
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
  const { required, optional } = plugin.dependencies;
  if (required.length === 0 && optional.length === 0) return { required, optional };
  const enabled = new Set((await serverPlugins.list()).filter((p) => p.enabled).map((p) => p.id));
  return { required: required.filter((id) => !enabled.has(id)), optional: optional.filter((id) => !enabled.has(id)) };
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

// The properties a settings form draws: what the manifest spec lists. Others are left to the plugin's own panel.
type Property = {
  type?: string;
  title?: string;
  description?: string;
  enum?: string[];
  writeOnly?: boolean;
  target?: PluginTarget;
  items?: { type?: string };
  /** The heading the field is listed under. */
  group?: string;
  /** A boolean setting the field is shown only while it is on. */
  when?: string;
  /** What must restart for a change to apply: the plugin, or the app, which loads plugins' UI as it connects. */
  restart?: "plugin" | "app";
};
const formTypes = ["string", "number", "integer", "boolean"];
const isList = (p: Property) => p.type === "array" && p.items?.type === "string";
const secretHidden = "[hidden]";

/** The plugin's settings the generic form can draw, in the manifest's order. */
function formFields(plugin: PluginInfo, target: PluginTarget): [string, Property][] {
  return Object.entries((plugin.settings as { properties?: Record<string, Property> } | null)?.properties ?? {})
    .filter(([, p]) => !p.target || p.target === target)
    .filter(([, p]) => (p.type && formTypes.includes(p.type)) || isList(p));
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

function SettingsFields({ plugin, fields }: { plugin: PluginInfo; fields: [string, Property][] }) {
  const group = useContext(Group);
  const pluginApi = pluginsFor(group);
  const restarts = useRestarts();
  const stored = useAsync(() => pluginApi.settings(plugin.id));
  const [edits, setEdits] = useState<Record<string, unknown>>({});
  // Text typed into a list field but not added yet: it is a change too, and leaving the field adds it.
  const [drafts, setDrafts] = useState<Record<string, boolean>>({});
  // Discarding draws the fields afresh, which clears text typed into them.
  const [generation, setGeneration] = useState(0);
  const [status, setStatus] = useState<{ error?: string; saved?: boolean; saving?: boolean }>({});
  if (!stored.data) return stored.error ? <p role="alert" className="text-sm text-destructive">{stored.error}</p> : null;

  // Stored values, with the edits over them. An untouched secret goes back as "[hidden]".
  const values: Record<string, unknown> = { ...stored.data, ...edits };
  const changed = fields.filter(([key]) => key in edits && !same(edits[key], stored.data?.[key]));
  const dirty = changed.length > 0 || Object.values(drafts).some(Boolean);
  const set = (key: string, value: unknown) => {
    setEdits((before) => ({ ...before, [key]: value }));
    setStatus({});
  };
  const save = async () => {
    setStatus({ saving: true });
    try {
      await pluginApi.setSettings(plugin.id, values);
      if (plugin.enabled) {
        for (const [, p] of changed) {
          if (p.restart === "plugin") restarts.add({ kind: "plugin", group, plugin: plugin.id, name: plugin.name });
          if (p.restart === "app") restarts.add({ kind: "app", plugin: plugin.id, name: plugin.name });
        }
      }
      setEdits({});
      setDrafts({});
      setStatus({ saved: true });
      stored.reload();
    } catch (e) {
      setStatus({ error: errorMessage(e) });
    }
  };

  // Fields in groups, in the order each group first appears; ungrouped fields come first.
  const groups = new Map<string, [string, Property][]>();
  for (const field of fields) {
    if (field[1].when && values[field[1].when] !== true) continue;
    const name = field[1].group ?? "";
    groups.set(name, [...(groups.get(name) ?? []), field]);
  }
  const ordered = [...groups].sort(([a], [b]) => Number(a !== "") - Number(b !== ""));

  return (
    <form className="plugin-settings-form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      {ordered.map(([name, members]) => (
        <fieldset key={name} className="plugin-settings-group">
          {name && <legend className="plugin-settings-legend">{name}</legend>}
          {members.map(([key, p]) => (
            <SettingField key={`${key}-${generation}`} name={key} property={p} value={values[key]} onChange={(value) => set(key, value)}
              hasSecret={p.writeOnly && stored.data?.[key] === secretHidden}
              onDraftChange={(draft) => setDrafts((before) => before[key] === (draft !== "") ? before : { ...before, [key]: draft !== "" })} />
          ))}
        </fieldset>
      ))}
      <div className="plugin-settings-actions">
        <Button type="submit" size="sm" disabled={!dirty || status.saving}>{status.saving ? "Saving…" : "Save"}</Button>
        {dirty && <Button type="button" size="sm" variant="ghost" onClick={() => { setEdits({}); setDrafts({}); setGeneration((n) => n + 1); setStatus({}); }}>Discard</Button>}
        {dirty && <span className="text-xs text-muted-foreground">Unsaved changes</span>}
        {status.saved && <span role="status" className="text-xs text-muted-foreground">Saved</span>}
        {status.error && <span role="alert" className="text-xs text-destructive">{status.error}</span>}
      </div>
    </form>
  );
}

function RestartNote({ restart }: { restart?: Property["restart"] }) {
  if (!restart) return null;
  const text = restart === "app" ? "Applies when the app restarts" : "Applies when the plugin restarts";
  return (
    <span className="plugin-setting-restart" role="img" aria-label={text} title={text}>
      <RotateCw size={10} aria-hidden="true" />
    </span>
  );
}

function SettingField({ name, property: p, value, hasSecret, onChange, onDraftChange }: {
  name: string;
  property: Property;
  value: unknown;
  hasSecret?: boolean;
  onChange: (value: unknown) => void;
  onDraftChange?: (draft: string) => void;
}) {
  const id = useId();
  const label = p.title ?? name;
  const hintId = `${id}-hint`;
  const hint = p.description && <p id={hintId} className="text-xs text-muted-foreground">{p.description}</p>;
  if (p.type === "boolean") {
    return (
      <div className="plugin-setting plugin-setting-switch">
        <div className="grid gap-0.5">
          <span className="plugin-setting-label"><Label htmlFor={id}>{label}</Label><RestartNote restart={p.restart} /></span>
          {hint}
        </div>
        <Switch id={id} checked={value === true} onCheckedChange={onChange} aria-describedby={p.description ? hintId : undefined} />
      </div>
    );
  }
  const stored = hasSecret && value === secretHidden;
  const clearing = hasSecret && value === "";
  const text = !stored && (typeof value === "string" || typeof value === "number") ? String(value) : "";
  const numeric = p.type === "number" || p.type === "integer";
  return (
    <div className="plugin-setting">
      <span className="plugin-setting-label">
        <Label htmlFor={id}>{label}</Label><RestartNote restart={p.restart} />
        {hasSecret && (
          <Button type="button" size="sm" variant="ghost" className="ms-auto"
            aria-label={`${clearing ? "Undo clearing" : "Clear"} ${label}`}
            onClick={() => onChange(clearing ? secretHidden : "")}>
            {clearing ? "Undo" : "Clear"}
          </Button>
        )}
      </span>
      {isList(p) ? (
        <ListInput id={id} value={Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : []} onChange={onChange}
          onDraftChange={onDraftChange} placeholder="Type and press Enter" aria-describedby={p.description ? hintId : undefined} />
      ) : p.enum ? (
        <Select value={text} onChange={onChange} id={id}>
          {p.enum.map((option) => <option key={option} value={option}>{option}</option>)}
        </Select>
      ) : (
        <Input
          id={id}
          className={numeric ? "w-32" : undefined}
          type={p.writeOnly ? "password" : numeric ? "number" : "text"}
          autoComplete={p.writeOnly ? "off" : undefined}
          placeholder={clearing ? "Will be cleared when you save." : stored ? "Stored. Type to replace it." : undefined}
          aria-describedby={p.description ? hintId : undefined}
          value={text}
          onChange={(e) => {
            const next = e.target.value;
            // Erasing an unfinished replacement must not delete a stored key.
            if (hasSecret && !next) onChange(secretHidden);
            else onChange(numeric ? (next === "" ? undefined : Number(next)) : next);
          }}
        />
      )}
      {hint}
    </div>
  );
}
