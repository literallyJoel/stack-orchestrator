import { useState } from "react";
import { PluginSlot, Select } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Textarea } from "/sdk/bandstand/textarea.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import { useHandoffJob } from "./hooks.js";
import { providerLabel } from "./parts.jsx";

/**
 * Where a handoff runs and what it is told, for one run. A provider plugin's
 * own fields are its handoff.providerOptions placements, drawn once its
 * Options have loaded (docs/handoff-provider.md).
 */
export function HandoffForm({ repo, initialPrompt, label, overview, onStarted }) {
  const [provider, setProvider] = useState(overview.default);
  const [cliModel, setCliModel] = useState(overview.settings.cliModels[overview.default]?.model ?? "");
  const [modelProvider, setModelProvider] = useState("");
  const models = useCall(modelProvider && modelProvider === provider ? "agents.Models" : "", provider);
  const [mode, setMode] = useState(overview.settings.runtimeMode);
  // A provider plugin's choice, set by its handoff.providerOptions fields.
  const [choice, setChoice] = useState();
  const [prompt, setPrompt] = useState(initialPrompt);
  const launch = useHandoffJob();

  const chosen = overview.providers.find((p) => p.id === provider);
  const isPlugin = !!chosen?.plugin;
  const loadOptions = isPlugin && chosen.ready;
  const pluginOptions = useCall(loadOptions ? "handoff.Options" : "", provider, repo.path);
  const options = loadOptions ? (pluginOptions.data ?? null) : null;
  const offered = (isPlugin ? options?.modes : overview.modes) ?? [];
  const runMode = offered.some((m) => m.value === mode) ? mode : (offered[offered.length - 1]?.value ?? "");
  const fieldProps = options && {
    provider,
    repo: { name: repo.name, path: repo.path },
    options,
    choice: choice ?? options.choice,
    onChange: setChoice,
  };
  const ready = !!chosen?.ready && prompt.trim() !== "" && runMode !== "" && (!isPlugin || !!options);

  const start = async () => {
    if (launch.starting || !ready) return;
    const req = { title: label(chosen.name), prompt, repoPath: repo.path, provider, runtimeMode: runMode };
    if (isPlugin) {
      req.choice = fieldProps.choice;
    } else {
      req.cliModel = cliModel.trim();
    }
    try {
      const info = await launch.start(req);
      if (info) onStarted(info, chosen.name);
    } catch {
      // launch.error shows why.
    }
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void start();
      }}
    >
      <label className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Run with</span>
        <Select
          value={provider}
          onChange={(p) => {
            setProvider(p);
            setChoice(undefined);
            setCliModel(overview.settings.cliModels[p]?.model ?? "");
          }}
        >
          {overview.providers.map((p) => (
            <option key={p.id} value={p.id}>
              {providerLabel(p)}
            </option>
          ))}
        </Select>
        <span className="text-xs text-muted-foreground">Applies to this run. The default and backups are set in Settings.</span>
      </label>

      {!isPlugin && chosen && (
        <label className="flex flex-col gap-1 text-sm">
          <span className="font-medium">Model</span>
          <input
            list="cli-models"
            className="h-9 rounded-md border bg-background px-3 text-sm"
            value={cliModel}
            placeholder="Agent default"
            onChange={(e) => setCliModel(e.target.value)}
            onFocus={() => models.error ? models.reload() : setModelProvider(provider)}
          />
          <datalist id="cli-models">
            {models.data?.map((m) => (
              <option key={m} value={m} />
            ))}
          </datalist>
          {models.error && !models.loading && (
            <span role="status" className="text-xs text-muted-foreground">
              Model suggestions unavailable. You can still enter a model or use the agent default.
            </span>
          )}
        </label>
      )}

      {!chosen?.ready && chosen && <p className="text-sm text-muted-foreground">{chosen.note || `${chosen.name} is unavailable`}.</p>}
      {loadOptions && pluginOptions.error && (
        <div className="flex items-center justify-between gap-2">
          <p role="alert" className="text-sm text-destructive">{pluginOptions.error}</p>
          <Button type="button" variant="outline" disabled={pluginOptions.loading} onClick={pluginOptions.reload}>Retry</Button>
        </div>
      )}

      {fieldProps && <PluginSlot name="handoff.providerOptions" plugin={provider} props={fieldProps} />}

      {offered.length > 0 && (
        <label className="flex flex-col gap-1 text-sm">
          <span className="font-medium">Run mode</span>
          <Select value={runMode} onChange={setMode}>
            {offered.map((m) => (
              <option key={m.value} value={m.value}>
                {m.label}
              </option>
            ))}
          </Select>
        </label>
      )}

      <label className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Prompt</span>
        <Textarea rows={8} value={prompt} onChange={(e) => setPrompt(e.target.value)} className="font-mono text-xs" />
      </label>
      <span className="text-xs text-muted-foreground">The app also tells the agent not to push, open pull requests, or change remotes.</span>

      {launch.error && (
        <p role="alert" className="text-sm text-destructive">
          {launch.error}
        </p>
      )}

      <div className="flex justify-end">
        <Button type="submit" disabled={launch.starting || !ready}>
          {launch.starting ? "Starting…" : chosen ? label(chosen.name) : "Start"}
        </Button>
      </div>
    </form>
  );
}
