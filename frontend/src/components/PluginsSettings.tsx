import { can } from "@/lib/host";
import { createContext, useContext, useEffect, useRef, useState } from "react";
import { pluginApi, type PluginInfo, type PluginOffer } from "@/lib/api";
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
import type { PluginGroup } from "@/lib/pluginUpdates";
import { useRestarts } from "@/lib/restarts";
import { usePlacements } from "@/plugins/placements";
import { Placement } from "@/plugins/Slot";
import { NeedsNote, PluginNames } from "./PluginNames";
import { formFields, SettingsFields } from "./PluginSettingsForm";
import { ErrorDetails } from "./ErrorDetails";
import { ErrorBoundary } from "./ErrorBoundary";
import { ReleaseNotes, ReleasePreview } from "./ReleaseNotes";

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

/** The full inventory in Plugins, or just the pending updates in Updates. */
export function PluginsSettings({ group, server = group, updatesOnly = false, transportsOnly = false }: {
  group: PluginGroup; server?: PluginGroup; updatesOnly?: boolean; transportsOnly?: boolean;
}) {
  const { plugins, offers, updates } = group;
  const { reload } = plugins;
  const [justInstalled, setJustInstalled] = useState<string>();
  const newCard = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (newCard.current) {
      newCard.current.focus();
      setJustInstalled(undefined);
    }
  }, [justInstalled, plugins.data]);

  if (plugins.error) return <ErrorDetails message="Couldn’t load the installed plugins." error={plugins.error} />;
  const catalogueError = offers.error
    ? <ErrorDetails message="The plugin catalogue is unavailable. Try again later." error={offers.error} />
    : null;
  if (updatesOnly && !updates.length) return catalogueError;
  if (!plugins.data) return <p className="text-sm text-muted-foreground">Loading plugins…</p>;
  const installed = plugins.data;
  const rows = updatesOnly ? updates : transportsOnly
    ? group.installed.filter(({ plugin }) => plugin.placements.some((p) => p.slot === "connection.targetForm"))
    : group.installed;
  const names = Object.fromEntries([
    ...Object.entries(server.offers.data ?? {}).map(([id, offer]) => [id, offer.name]),
    ...(server.plugins.data ?? []).map((p) => [p.id, p.name]),
  ]);
  return (
    <Group.Provider value={group.target}>
      <div className={updatesOnly ? "grid gap-2" : "grid gap-4"}>
        <PluginNames.Provider value={names}>
          {rows.length === 0 ? <p className="text-sm text-muted-foreground">{transportsOnly ? "No transports installed." : "No plugins installed."}</p> : (
            <ul className="grid gap-3" role="list">
              {rows.map(({ plugin, offer }) => (
                <li key={plugin.id} tabIndex={-1} ref={justInstalled === plugin.id ? newCard : undefined}>
                  <ErrorBoundary fallback={(e) => <p role="alert" className="text-sm text-destructive">{plugin.name} could not be shown: {e.message}</p>}>
                    <PluginCard plugin={plugin} offer={offer} updatesOnly={updatesOnly} onChanged={reload} />
                  </ErrorBoundary>
                </li>
              ))}
            </ul>
          )}
          {!updatesOnly && catalogueError}
          {!updatesOnly && group.allowed && offers.data && (
            <AvailablePlugins installed={installed} catalogue={offers.data} transportsOnly={transportsOnly}
              onInstalled={(id) => { setJustInstalled(id); reload(); }} />
          )}
        </PluginNames.Provider>
      </div>
    </Group.Provider>
  );
}

/** Compatible plugins not yet installed on this host. */
function AvailablePlugins({ installed, catalogue, transportsOnly, onInstalled }: {
  transportsOnly: boolean;
  installed: PluginInfo[]; catalogue: Record<string, PluginOffer>; onInstalled: (id: string) => void;
}) {
  const target = useContext(Group);
  const names = useContext(PluginNames);
  const [installing, setInstalling] = useState<string | null>(null);
  const [error, setError] = useState<{ id: string; message: string }>();
  const offers = Object.entries(catalogue)
    .filter(([id, offer]) => (!transportsOnly || offer.transport) && !offer.from && !installed.some((p) => p.id === id))
    .map(([id, offer]) => ({ id, ...offer }))
    .sort((a, b) => a.name.localeCompare(b.name));
  if (offers.length === 0) return null;

  const install = async (id: string, version: string) => {
    setInstalling(id);
    setError(undefined);
    try {
      await pluginsFor(target).install(id, version);
      onInstalled(id);
    } catch (e) {
      setError({ id, message: errorMessage(e) });
    } finally {
      setInstalling(null);
    }
  };
  return (
    <Collapsible defaultOpen={target === "client"}>
      <CollapsibleTrigger className="group flex w-full items-center gap-2 text-sm font-bold">
        <ChevronDown className="size-4 transition-transform group-data-[panel-open]:rotate-180" aria-hidden="true" />
        Available to install ({offers.length})
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul className="mt-3 grid gap-2" role="list">
          {offers.map((offer) => (
            <li key={offer.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-4">
              <div className="grid min-w-0 flex-[1_1_14rem] gap-0.5 [overflow-wrap:anywhere]">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-bold">{offer.name}</span>
                  <span className="text-xs text-muted-foreground">{offer.version}</span>
                </div>
                {offer.description && <p className="text-sm text-muted-foreground">{offer.description}</p>}
                {!!offer.required?.length && (
                  <p className="mt-1 text-xs font-medium">
                    Also installs and enables {offer.required.map((id) => names[id] ?? id).join(", ")} on the server if needed.
                  </p>
                )}
              </div>
              <Button size="sm" variant="outline" disabled={installing !== null} onClick={() => void install(offer.id, offer.version)}>
                {installing === offer.id ? "Installing…" : `Install ${offer.name}`}
              </Button>
              {error?.id === offer.id && (
                <div className="min-w-0 basis-full">
                  <ErrorDetails message={`Couldn’t install ${offer.name}.`} error={error.message} />
                </div>
              )}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}

function stateOf(p: PluginInfo): { label: string; tone?: StatusTone } {
  if (p.incompatible.length > 0) return { label: "Incompatible", tone: "warning" };
  if (!p.enabled) return { label: "Disabled" };
  if (p.state === "stopped" && p.message) return { label: "Paused", tone: "warning" };
  if (p.state === "crashed") return { label: "Crashed", tone: "destructive" };
  if (p.state === "running") return p.message ? { label: "Limited", tone: "warning" } : { label: "Running", tone: "positive" };
  return { label: "Starting", tone: "neutral" };
}

function PluginCard({ plugin, offer, updatesOnly, onChanged }: {
  plugin: PluginInfo; offer?: PluginOffer; updatesOnly: boolean; onChanged: () => void;
}) {
  const group = useContext(Group);
  const pluginApi = pluginsFor(group);
  const restarts = useRestarts();
  // A plugin's own settings panel replaces the generic form in its card.
  const panels = usePlacements("settings.section").filter((p) => p.plugin === plugin.id && p.category === "plugin");
  const fields = formFields(plugin, group);
  const hasSettings = can("PluginService.SetSettings") && (panels.length > 0 || fields.length > 0);
  // A catalogue refresh must never change the version being confirmed.
  const [reviewing, setReviewing] = useState<PluginOffer>();
  if (reviewing && (reviewing.version !== offer?.version || reviewing.from !== offer.from)) setReviewing(undefined);
  const [pending, setPending] = useState<Pending | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const state = stateOf(plugin);
  const update = offer && { plugin: plugin.id, from: offer.from, to: offer.version, url: offer.url };

  const run = async (change: () => Promise<Pending | null>) => {
    setBusy(true);
    setError(null);
    try {
      const preview = await change();
      if (preview) {
        setPending(preview);
        return;
      }
      restarts.forget({ kind: "plugin", group, plugin: plugin.id, name: plugin.name });
      onChanged();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const toggle = (on: boolean, confirmed = false) => run(async () => {
    if (!confirmed && on) {
      const unmet = await unmetDependencies(plugin);
      if (plugin.tools.length || unmet.required.length || unmet.optional.length) {
        return { kind: "enable", unmet };
      }
    } else if (!confirmed) {
      const dependents = await pluginApi.dependents(plugin.id);
      if (dependents.length) {
        return { kind: "disable", dependents };
      }
    }
    if (on) await pluginApi.enable(plugin.id);
    else await pluginApi.disable(plugin.id);
    return null;
  });
  const install = (version: string) => {
    setReviewing(undefined);
    void run(async () => {
      await pluginApi.install(plugin.id, version);
      return null;
    });
  };
  const confirm = () => {
    if (!pending) return;
    void toggle(pending.kind === "enable", true);
    setPending(null);
  };

  const versions = (
    <span className="inline-flex flex-wrap items-center gap-1 text-xs tabular-nums">
      <span className="text-muted-foreground">{plugin.version}</span>
      {update && (
        <span className="font-semibold">
          → <ReleasePreview range={update}>{update.to}</ReleasePreview>
        </span>
      )}
    </span>
  );
  const heading = (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className={updatesOnly ? "flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-4 gap-y-1" : "grid min-w-0 flex-[1_1_12rem] gap-0.5 [overflow-wrap:anywhere]"}>
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-sm font-bold [overflow-wrap:anywhere]">{plugin.name}</h3>
          {!updatesOnly && versions}
          <StatusBadge tone={state.tone}>{state.label}</StatusBadge>
        </div>
        {updatesOnly && versions}
        {!updatesOnly && plugin.description && <p className="text-sm text-muted-foreground">{plugin.description}</p>}
      </div>
      {update && (
        <Dialog open={!!reviewing} onOpenChange={(open) => setReviewing(open ? offer : undefined)}>
          <Button size="sm" variant="outline" className="ms-auto" disabled={busy} aria-label={`Update ${plugin.name}`}
            onClick={() => setReviewing(offer)}>{busy && updatesOnly ? "Updating…" : "Update…"}</Button>
          <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Update {plugin.name}?</DialogTitle>
              <DialogDescription>
                From {update.from} to {update.to} {group === "client" ? "on this computer" : "on the server"}.
                {plugin.enabled && " The plugin restarts after updating."}
              </DialogDescription>
            </DialogHeader>
            <ReleaseNotes range={update} />
            <DialogFooter>
              <Button variant="outline" onClick={() => setReviewing(undefined)}>Cancel</Button>
              <Button onClick={() => install(update.to)}>Update</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
      {!updatesOnly && can(plugin.enabled ? "PluginService.Disable" : "PluginService.Enable") && (
        <Switch
          checked={plugin.enabled}
          disabled={busy || plugin.incompatible.length > 0}
          aria-label={`Enable ${plugin.name}`}
          onCheckedChange={(on) => void toggle(on)}
        />
      )}
    </div>
  );
  const failure = error && <p role="alert" className="text-sm text-destructive">{error}</p>;
  if (updatesOnly) return <article className="grid gap-1">{heading}{failure}</article>;

  return (
    <article className="grid gap-3 rounded-lg border bg-card p-4">
      {heading}

      {plugin.incompatible.length > 0 && (
        <ul className="list-disc pl-5 text-sm text-muted-foreground">
          {plugin.incompatible.map((reason) => <li key={reason}>{reason}</li>)}
        </ul>
      )}
      {plugin.features.length > 0 && <FeatureList plugin={plugin} onChanged={onChanged} />}
      {plugin.enabled && (plugin.state === "stopped" || plugin.state === "running") && plugin.message && (
        <p role="status" className="text-sm [overflow-wrap:anywhere]">{plugin.message}</p>
      )}
      {plugin.enabled && plugin.state === "crashed" && <Crash id={plugin.id} message={plugin.message} />}
      {failure}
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
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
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
  const names = useContext(PluginNames);
  return (
    <ul className="grid gap-2 text-sm">
      {dependents.map((d) => (
        <li key={d.plugin}>
          <span className="font-bold">{names[d.plugin] ?? d.plugin}</span>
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

function FeatureList({ plugin, onChanged }: { plugin: PluginInfo; onChanged: () => void }) {
  const running = plugin.enabled && plugin.state === "running";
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
    const offer = (await serverPlugins.offers())[id];
    if (!offer) throw new Error(`No compatible version of ${id} is available to install on the server.`);
    if (offer.from) throw new Error(`${id} is already installed on the server.`);
    await serverPlugins.install(id, offer.version);
  };
  return (
    <div className="grid gap-1.5">
      <h4 className="text-sm font-bold">Features</h4>
      <ul className="grid gap-1.5 text-sm" role="list">
        {plugin.features.map((f) => (
          <li key={f.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span>{f.label}</span>
            {running && f.available ? <StatusBadge tone="positive">On</StatusBadge> : <StatusBadge>Off</StatusBadge>}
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
  const names = useContext(PluginNames);
  const list = (ids: string[]) => ids.map((id) => names[id] ?? id).join(", ");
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
      {required.length > 0 && <p>Needs {list(required)} to be enabled.</p>}
      {optional.length > 0 && <p className="text-muted-foreground">Does more with {list(optional)}, if enabled.</p>}
    </div>
  );
}

// Matches the tiers and Ask first default of the core tools in the agent settings.
function ToolRow({ tool }: { tool: Tool }) {
  return (
    <li className="grid gap-1 px-3 py-2 text-xs">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-auto font-mono">{tool.name}</span>
        {tool.badge === "interrupting" && <Badge className={TONE.amber}>Interrupts your work</Badge>}
        {tool.badge === "reversible" && <Badge className={TONE.blue}>Changes state</Badge>}
        {tool.askFirst && <Badge className={TONE.neutral}>Ask first</Badge>}
      </div>
      <p className="text-muted-foreground">{tool.description}</p>
    </li>
  );
}
