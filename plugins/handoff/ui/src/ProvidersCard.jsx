import { useRef, useState } from "react";
import { can, call, InlineStatus, Select } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { overviewChanged, useOverview } from "./hooks.js";
import { providerLabel } from "./parts.jsx";
import "./style.css";

function ProviderOptions({ providers, selected, exclude }) {
  // A saved provider survives while its plugin is disabled.
  return (
    <>
      {selected && !providers.some((p) => p.id === selected) && <option value={selected}>{selected} (unavailable)</option>}
      {providers
        .filter((p) => p.id !== exclude || p.id === selected)
        .map((p) => <option key={p.id} value={p.id}>{providerLabel(p)}</option>)}
    </>
  );
}

export default function ProvidersCard() {
  const handoffs = useOverview();
  const writing = useRef(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(null);
  const [modelEdits, setModelEdits] = useState({});
  const [lastSave, setLastSave] = useState(null);

  if (!handoffs.data) {
    return handoffs.error ? <p className="text-sm text-destructive">{handoffs.error}</p> : <InlineStatus text="Loading providers…" busy />;
  }
  const { settings, providers, maxBackups, modes } = handoffs.data;
  // Refreshing the overview launches the agent CLIs. Keep the accepted changes
  // visible until a new overview supplies the server's normalized values.
  const current = lastSave?.previous === settings ? lastSave.next : settings;
  const slots = Array.from({ length: maxBackups }, (_, i) => i);
  const fallback = providers.find((p) => p.id === handoffs.data.default);
  if (!can("handoff.SetSettings")) {
    const unavailable = current.defaultProvider ? `${current.defaultProvider} (unavailable)` : "None available";
    return <p>Default provider: {fallback ? providerLabel(fallback) : unavailable}</p>;
  }
  const busy = saving || handoffs.loading;

  const save = async (next) => {
    if (writing.current || busy) return;
    writing.current = true;
    setSaving(true);
    setError(null);
    try {
      await call("handoff.SetSettings", next);
      setLastSave({ previous: settings, next });
      overviewChanged();
      return true;
    } catch (failure) {
      setError(failure.message);
    } finally {
      writing.current = false;
      setSaving(false);
    }
  };

  const dirty = Object.keys(modelEdits).length > 0;
  const saveModels = async (event) => {
    event.preventDefault();
    if (!dirty) return;
    const cliModels = { ...current.cliModels, ...modelEdits };
    if (await save({ ...current, cliModels })) setModelEdits({});
  };

  const discardModels = () => {
    setModelEdits({});
    setError(null);
  };

  return (
    <fieldset disabled={busy} className="flex min-w-0 flex-col gap-4">
      <label className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Default provider</span>
        <Select value={current.defaultProvider} onChange={(v) => void save({ ...current, defaultProvider: v })}>
          <option value="">Whichever is ready first</option>
          <ProviderOptions providers={providers} selected={current.defaultProvider} />
        </Select>
        <span className="text-xs text-muted-foreground">The Commit and Merge buttons use this unless you choose another in their form.</span>
      </label>

      <label className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Run mode</span>
        <Select value={current.runtimeMode} onChange={(v) => void save({ ...current, runtimeMode: v })}>
          {modes.map((m) => (
            <option key={m.value} value={m.value}>
              {m.label}
            </option>
          ))}
        </Select>
        <span className="text-xs text-muted-foreground">
          How much the agent may do without asking, on every provider. A provider runs at most what its own account allows.
        </span>
      </label>

      <div className="grid gap-3 sm:grid-cols-2">
        {slots.map((i) => (
          <label key={i} className="flex flex-col gap-1 text-sm">
            <span className="font-medium">Backup provider {i + 1}</span>
            <Select
              value={current.backupProviders[i] ?? ""}
              onChange={(v) =>
                void save({ ...current, backupProviders: slots.map((j) => (j === i ? v : (current.backupProviders[j] ?? ""))) })
              }
            >
              <option value="">None</option>
              <ProviderOptions providers={providers} selected={current.backupProviders[i]} exclude={current.defaultProvider} />
            </Select>
          </label>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        If the default fails, the backups are tried in order. Each one gets a note to check the repo first. Backup models inside a
        provider are a separate setting, and a provider tries its own models before the next one.
      </p>
      {fallback && !fallback.ready && (
        <p className="text-sm text-muted-foreground">
          {fallback.name} is not ready yet: {fallback.note}.
        </p>
      )}
      <form className="flex flex-col gap-3 border-t pt-4" onSubmit={saveModels}>
        <div className="flex flex-col gap-0.5">
          <span className="text-sm font-medium">Models</span>
          <span className="text-xs text-muted-foreground">
            Each command-line agent uses its own model. Backup models are tried in order when that agent's run fails, before the next provider.
          </span>
        </div>
        {providers
          .filter((p) => !p.plugin)
          .map((p) => (
            <AgentModels
              key={p.id}
              agent={p.id}
              name={p.name}
              slots={slots}
              value={modelEdits[p.id] ?? current.cliModels[p.id] ?? { model: "", backups: [] }}
              onChange={(models) => setModelEdits({ ...modelEdits, [p.id]: models })}
            />
          ))}
        <div className="flex flex-wrap items-center justify-end gap-2">
          {busy && <InlineStatus text={saving ? "Saving…" : "Refreshing providers…"} busy />}
          {dirty && (
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={discardModels}>
              Discard
            </Button>
          )}
          <Button type="submit" size="sm" disabled={!dirty || busy}>
            Save models
          </Button>
        </div>
      </form>

      {(error || handoffs.error) && (
        <p role="alert" className="text-sm text-destructive">
          {error || handoffs.error}
        </p>
      )}
    </fieldset>
  );
}

function AgentModels({ agent, name, slots, value, onChange }) {
  const suggestions = useCall("agents.Models", agent);
  const { model, backups } = value;
  const listId = `models-${agent}`;
  return (
    <div role="group" aria-label={name} className="grid gap-2 sm:grid-cols-[8rem_1fr_1fr_1fr] sm:items-end">
      <span className="text-sm font-medium sm:pb-2">{name}</span>
      <label className="flex flex-col gap-1 text-xs text-muted-foreground">
        Model
        <Input list={listId} value={model} title={model} placeholder="Agent default" onChange={(e) => onChange({ model: e.target.value, backups })} />
      </label>
      {slots.map((i) => (
        <label key={i} className="flex flex-col gap-1 text-xs text-muted-foreground">
          Backup {i + 1}
          <Input
            list={listId}
            value={backups[i] ?? ""}
            title={backups[i]}
            placeholder="None"
            onChange={(e) => onChange({ model, backups: slots.map((j) => (j === i ? e.target.value : (backups[j] ?? ""))) })}
          />
        </label>
      ))}
      <datalist id={listId}>
        {(suggestions.data ?? []).map((m) => (
          <option key={m} value={m} />
        ))}
      </datalist>
    </div>
  );
}
