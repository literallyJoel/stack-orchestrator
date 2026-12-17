import { createContext, useContext, useEffect, useEffectEvent, useState, type ReactNode } from "react";
import { Popover as PopoverPrimitive } from "@base-ui/react/popover";
import { Menu } from "@base-ui/react/menu";
import { capabilities } from "@/lib/host";
import { Check, ChevronDown, Monitor, Plus, Puzzle, Server } from "lucide-react";
import { clientPluginApi, connectionApi, type ConnectionState, type PluginInfo, type Target } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverDescription, PopoverHeader, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { placementsOf, type Placed } from "@/plugins/placements";
import { ErrorDetails } from "./ErrorDetails";
import { Placement } from "@/plugins/Slot";

/** A saved server being added or changed, and the form of the transport that reaches it. */
type Editing = { server: Target; form: Placed };
type Pending = { name: string; cancel?: () => void };
type OpenTransports = () => void;
const ServerPopover = createContext<ReturnType<typeof PopoverPrimitive.createHandle<OpenTransports>> | undefined>(undefined);

export function ServerConnection({ state, children }: { state?: ConnectionState; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState<Pending>();
  const [editing, setEditing] = useState(false);
  const [handle] = useState(() => PopoverPrimitive.createHandle<OpenTransports>());
  // The recovery screen and the workspace have different picker triggers.
  // A background reconnect must not discard an unfinished server form.
  const connected = state?.status === "connected";
  const screenChanged = useEffectEvent(() => {
    if (!editing && !pending) setOpen(false);
  });
  useEffect(() => { screenChanged(); }, [connected]);
  // A connection in progress keeps the picker open until it finishes or is cancelled. A server
  // being added or changed keeps it open too, but for its trigger or the form's own buttons: a
  // plugin's prompt, such as the SSH plugin's during an install, is drawn outside the picker, and
  // answering it must not close the picker and lose the form.
  const change = (next: boolean, reason: PopoverPrimitive.Root.ChangeEventReason) => {
    if (pending) return;
    if (!next && editing && reason !== "trigger-press") return;
    setOpen(next);
  };
  return (
    <ServerPopover.Provider value={handle}>
      {children}
      <Popover handle={handle} open={open} onOpenChange={(next, details) => change(next, details.reason)}>
        {({ payload: openTransports }) => <PopoverContent align="end" className="w-[26rem] transform-gpu wrap-anywhere">
          <PopoverHeader>
            <div className="flex flex-wrap items-center justify-between gap-1">
              <PopoverTitle>Servers</PopoverTitle>
              {openTransports && !editing && !pending && (
                <Button type="button" size="sm" variant="ghost" onClick={() => { setOpen(false); openTransports(); }}>
                  <Puzzle aria-hidden="true" /> Manage Transports
                </Button>
              )}
            </div>
            <PopoverDescription>Choose where Stack Orchestrator runs Git and Docker Compose.</PopoverDescription>
          </PopoverHeader>
          {open && (
            <ServerList state={state} pending={pending} setPending={setPending} onEditing={setEditing}
              hasPluginSettings={!!openTransports} onConnected={() => setOpen(false)} />
          )}
        </PopoverContent>}
      </Popover>
    </ServerPopover.Provider>
  );
}

export function ServerConnectionTrigger({ state, children, onManageTransports }: {
  state?: ConnectionState;
  children?: ReactNode;
  /** Setup and connection recovery have no workspace settings yet. */
  onManageTransports?: OpenTransports;
}) {
  const label = state?.label === "this computer" ? "This computer" : state?.label ?? "Servers";
  const handle = useContext(ServerPopover);
  if (!capabilities.transports) return null;
  if (children) {
    return (
      <PopoverTrigger handle={handle} render={<Button variant="ghost" size="sm" className="w-fit max-w-full" />}>
        {children}
      </PopoverTrigger>
    );
  }
  return (
    // Keep an unfinished form anchored when reconnection replaces the sidebar.
    <PopoverTrigger id="server-picker-trigger" handle={handle} payload={onManageTransports} render={<Button variant="outline" size="sm" className="group w-fit max-w-full" aria-label={`Servers · ${label}`} />}>
      {state?.target.transport === "local" ? <Monitor aria-hidden="true" /> : <Server aria-hidden="true" />}
      <span className="truncate">{label}</span>
      <ChevronDown aria-hidden="true" className="-me-0.5 opacity-70 transition-transform group-data-[popup-open]:rotate-180" />
    </PopoverTrigger>
  );
}

function ServerList({ state, pending, setPending, onEditing, onConnected, hasPluginSettings }: {
  hasPluginSettings: boolean;
  state?: ConnectionState;
  pending?: Pending;
  setPending: (attempt?: Pending) => void;
  /** Hears whether a server is being added or changed. */
  onEditing: (editing: boolean) => void;
  onConnected: () => void;
}) {
  const servers = useAsync(connectionApi.servers);
  // Transports are plugins on this computer, so their forms need no server.
  const clientPlugins = useAsync(clientPluginApi.list);
  const forms = placementsOf([], clientPlugins.data ?? []).filter((p) => p.slot === "connection.targetForm");
  const [editing, setEditing] = useState<Editing>();
  useEffect(() => {
    onEditing(editing !== undefined);
    return () => onEditing(false);
  }, [editing, onEditing]);
  const [error, setError] = useState<string>();
  // The last failed connection, which the server's own form can offer a fix for.
  const [connectFailure, setConnectFailure] = useState<{ id: string; message: string }>();
  const connect = async (name: string, request: () => Promise<unknown>, id = "") => {
    setError(undefined);
    setConnectFailure(undefined);
    let cancelled = false;
    let finished = false;
    const cancel = async () => {
      cancelled = true;
      setPending({ name });
      setError(undefined);
      try {
        await connectionApi.cancelConnect();
      } catch (failure) {
        if (finished) return;
        cancelled = false;
        setError(errorMessage(failure));
        setPending({ name, cancel });
      }
    };
    setPending({ name, cancel });
    try {
      await request();
      onConnected();
    } catch (failure) {
      if (cancelled) return;
      setError(errorMessage(failure));
      setConnectFailure({ id, message: errorMessage(failure) });
    } finally {
      finished = true;
      setPending(undefined);
    }
  };

  if (pending) {
    return (
      <div className="grid grid-cols-1 gap-3">
        <p role="status" className="text-sm font-medium">{pending.cancel ? `Connecting to ${pending.name}…` : "Cancelling…"}</p>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <Button type="button" variant="outline" className="justify-self-start" disabled={!pending.cancel} onClick={pending.cancel}>Cancel</Button>
      </div>
    );
  }

  const problem = error ?? servers.error ?? clientPlugins.error;
  return (
    <div className="grid grid-cols-1 gap-3">
      {problem && <p role="alert" className="text-sm text-destructive">{problem}</p>}
      {editing ? (
        <ServerForm key={editing.server.id} {...editing}
          connectionError={connectFailure?.id === editing.server.id ? connectFailure.message : undefined}
          canRemove={!!editing.server.id && editing.server.id !== state?.target.id}
          onSaved={() => { setEditing(undefined); servers.reload(); }}
          onCancel={() => setEditing(undefined)} />
      ) : (
        <>
          <ul className="grid max-h-72 grid-cols-1 gap-2 overflow-y-auto" aria-label="Saved servers">
            <ServerRow name="This computer" local active={state?.target.transport === "local"}
              status={state?.status} onConnect={() => void connect("this computer", connectionApi.useLocal)} />
            {servers.data?.map((server) => {
              const form = forms.find((p) => p.plugin === server.transport);
              const plugin = clientPlugins.data?.find((p) => p.id === server.transport);
              // Until the plugins are listed, nothing is known to be missing.
              const needs = clientPlugins.data && fixFor(plugin) ? { id: server.transport, plugin, onFixed: clientPlugins.reload } : undefined;
              return (
                <ServerRow key={server.id} name={server.label ?? server.id} needs={needs} transport={plugin?.name ?? server.transport}
                  showInstall={!hasPluginSettings}
                  active={state?.target.id === server.id} status={state?.status}
                  changed={server.label !== state?.target.label || JSON.stringify(server.settings) !== JSON.stringify(state?.target.settings)}
                  onConnect={() => void connect(server.label ?? server.id, () => connectionApi.useServer(server.id), server.id)}
                  onEdit={form ? () => { setEditing({ server, form }); setError(undefined); } : undefined} />
              );
            })}
          </ul>
          {!hasPluginSettings && forms.length === 0 && servers.data?.length === 0 && clientPlugins.data && (
            <FirstConnection plugins={clientPlugins.data} onFixed={clientPlugins.reload} />
          )}
          <AddServer forms={forms} onChoose={(form) => {
            setEditing({ server: { id: "", transport: form.plugin }, form });
            setError(undefined);
          }} />
        </>
      )}
    </div>
  );
}

function AddServer({ forms, onChoose }: { forms: Placed[]; onChoose: (form: Placed) => void }) {
  if (!forms.length) return null;
  if (forms.length === 1) {
    return (
      <Button type="button" variant="outline" className="justify-self-start" onClick={() => onChoose(forms[0])}>
        <Plus aria-hidden="true" /> Add {forms[0].label}
      </Button>
    );
  }
  return (
    <Menu.Root modal={false}>
      <Menu.Trigger render={<Button type="button" variant="outline" className="justify-self-start" />}>
        <Plus aria-hidden="true" /> Add server <ChevronDown aria-hidden="true" />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Positioner sideOffset={5} align="start" className="z-50">
          <Menu.Popup className="max-h-(--available-height) min-w-40 max-w-(--available-width) overflow-y-auto rounded-lg border border-outline bg-popover p-1 text-sm text-popover-foreground shadow-[3px_3px_var(--shadow)]">
            {forms.map((form) => (
              <Menu.Item key={form.plugin} onClick={() => onChoose(form)}
                className="cursor-pointer rounded-md px-2.5 py-1.5 wrap-anywhere outline-none data-highlighted:bg-accent data-highlighted:text-accent-foreground">
                {form.label}
              </Menu.Item>
            ))}
          </Menu.Popup>
        </Menu.Positioner>
      </Menu.Portal>
    </Menu.Root>
  );
}

/** What a saved server's transport plugin needs before the server can be used, if anything. */
type Fix = "Install" | "Enable" | "Update";
type Needs = { id: string; plugin?: PluginInfo; onFixed: () => void };

function fixFor(plugin?: PluginInfo): Fix | undefined {
  if (!plugin) return "Install";
  if (plugin.incompatible.length > 0) return "Update";
  if (!plugin.enabled) return "Enable";
}

// Settings is only reachable after the first stack. A remote-only user
// needs a way to make their first connection before choosing a local folder.
function FirstConnection({ plugins, onFixed }: Pick<Needs, "onFixed"> & { plugins: PluginInfo[] }) {
  const offers = useAsync(clientPluginApi.offers);
  const installed = plugins.filter((p) => p.placements.some((placement) => placement.slot === "connection.targetForm") && fixFor(p));
  const available = Object.entries(offers.data ?? {}).filter(([, offer]) => offer.transport && !offer.from);
  return (
    <div className="grid gap-2">
      <p className="text-sm font-medium">Connect to another computer</p>
      {available.length > 0 && <p className="text-sm text-muted-foreground">Installing a connection plugin also enables it in this app.</p>}
      <div className="flex flex-wrap items-center gap-2">
        {installed.map((plugin) => (
          <ConnectionPluginButton key={plugin.id} id={plugin.id} name={plugin.name} plugin={plugin} onFixed={onFixed} />
        ))}
        {available.map(([id, offer]) => (
          <ConnectionPluginButton key={id} id={id} name={offer.name} onFixed={onFixed} />
        ))}
        {offers.error && <>
          <span role="alert" className="text-sm text-muted-foreground">Couldn’t check for connection plugins.</span>
          <Button size="sm" variant="outline" onClick={offers.reload}>Try again</Button>
        </>}
        {!installed.length && !available.length && !offers.error && (
          <span role="status" className="text-sm text-muted-foreground">
            {offers.loading ? "Checking for connection plugins…" : "No compatible connection plugins found."}
          </span>
        )}
      </div>
    </div>
  );
}

function NeedsPlugin(needs: Needs) {
  const { id, plugin } = needs;
  const catalogue = useAsync(() => plugin ? Promise.resolve(undefined) : clientPluginApi.available());
  const versions = catalogue.data?.plugins[id];
  const name = plugin?.name ?? versions?.[versions.length - 1]?.name ?? id;
  return (
    <>
      <span className="text-xs text-muted-foreground">Needs the {name} plugin</span>
      <ConnectionPluginButton {...needs} name={name} />
    </>
  );
}

function ConnectionPluginButton({ id, name, plugin, onFixed }: Needs & { name: string }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const fix = fixFor(plugin);
  if (!fix) return null;
  const run = async () => {
    setBusy(true);
    setError(undefined);
    try {
      await (fix === "Enable" ? clientPluginApi.enable(id) : clientPluginApi.installCompatible(id));
      onFixed();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void run()}>
        {busy ? "Working…" : `${fix} ${name}`}
      </Button>
      {error && (
        <div className="min-w-0 basis-full">
          <ErrorDetails message={`Couldn’t ${fix.toLowerCase()} ${name}.`} error={error} />
        </div>
      )}
    </>
  );
}

function ServerRow({ name, local, active, status, changed, needs, transport, showInstall, onConnect, onEdit }: {
  name: string;
  transport?: string;
  showInstall?: boolean;
  local?: boolean;
  active?: boolean;
  status?: string;
  changed?: boolean;
  needs?: Needs;
  onConnect: () => void;
  onEdit?: () => void;
}) {
  const Icon = local ? Monitor : Server;
  const connected = active && status === "connected";
  return (
    <li className="flex flex-wrap items-center gap-3 rounded-lg border px-3 py-2.5">
      <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium" title={name}>{name}</p>
        {transport && <p className="truncate text-xs text-muted-foreground">{transport}</p>}
      </div>
      {needs && (needs.plugin || showInstall ? <NeedsPlugin {...needs} /> :
        <span className="text-xs text-muted-foreground">Transport missing</span>)}
      {connected && (
        <span className="flex items-center gap-1 text-xs text-muted-foreground"><Check className="size-3.5" aria-hidden="true" /> Connected</span>
      )}
      {!needs && (!connected || changed) && (
        <Button type="button" variant="outline" size="sm" onClick={onConnect} aria-label={`Connect to ${name}`}>
          {active ? "Reconnect" : "Connect"}
        </Button>
      )}
      {onEdit && <Button type="button" variant="ghost" size="sm" onClick={onEdit} aria-label={`Edit ${name}`}>Edit</Button>}
    </li>
  );
}

// Pressing Enter can submit the form while its buttons are below the scroll area.
function revealSaveError(message: HTMLParagraphElement | null) {
  message?.scrollIntoView?.({ block: "nearest" });
}

/** Adds or changes a saved server: its transport's form, and the buttons that save or remove it. */
function ServerForm({ server, form, connectionError, canRemove, onSaved, onCancel }: Editing & {
  connectionError?: string;
  canRemove: boolean;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const [draft, setDraft] = useState(server);
  const [removing, setRemoving] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const change = (next: Target) => {
    setDraft(next);
    setError(undefined);
    setRemoving(false);
  };
  const save = async (request: () => Promise<unknown>) => {
    setSaving(true);
    setError(undefined);
    try {
      await request();
      onSaved();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      setSaving(false);
    }
  };
  return (
    <form className="grid grid-cols-1 gap-3" onSubmit={(event) => { event.preventDefault(); void save(() => connectionApi.saveServer(draft)); }}>
      <Placement placement={form} props={{ server: draft, onChange: change, error: connectionError }} />
      {error && <p ref={revealSaveError} role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={saving || removing}>Save server</Button>
        <Button type="button" variant="outline" disabled={saving} onClick={onCancel}>Back</Button>
        {canRemove && (
          <Button type="button" variant={removing ? "destructive" : "ghost"} disabled={saving}
            onClick={() => removing ? void save(() => connectionApi.deleteServer(server.id)) : setRemoving(true)}>
            {removing ? "Confirm removal" : "Remove server"}
          </Button>
        )}
      </div>
    </form>
  );
}
