import { useEffect, useState } from "react";
import { call, host, InlineStatus, onEvent, toast } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { useCall } from "@stack-orchestrator/plugin-ui/useCall.js";
import "./style.css";

/** The agents on this computer that connect through the app to the selected server. */
export default function Relay() {
  const status = useCall("mcp.RelayStatus");
  const [selected, setSelected] = useState();
  const [manualChoice, setManualChoice] = useState();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState();
  const current = status.data;
  const active = selected ?? current?.agents.filter((agent) => agent.selected).map((agent) => agent.id) ?? [];
  const manual = manualChoice ?? current?.manual ?? false;

  const reload = status.reload;
  useEffect(() => onEvent("mcp.relayChanged", reload), [reload]);

  const save = async () => {
    setError(undefined);
    setSaving(true);
    try {
      await call("mcp.RelayApply", active, manual);
      setSelected(undefined);
      setManualChoice(undefined);
    } catch (failure) {
      setError(failure.message);
    } finally {
      reload();
      setSaving(false);
    }
  };
  const copyToken = async () => {
    try {
      await host.copyText(await call("mcp.RelayToken"));
      toast("MCP token copied", { tone: "success" });
    } catch (failure) {
      setError(failure.message);
    }
  };

  if (!current && status.error) {
    return (
      <div className="grid gap-2 text-sm">
        <p role="alert">Can’t reach the local agent connection. Check that Agent connection is installed and enabled under Settings → Plugins → This computer.</p>
        <details className="text-xs text-muted-foreground">
          <summary className="cursor-pointer">Error details</summary>
          <p className="mt-1 [overflow-wrap:anywhere]">{status.error}</p>
        </details>
      </div>
    );
  }
  const problem = error ?? status.error ?? current?.problem;
  return (
    <div className="grid gap-3">
      {problem && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      {current ? (
        <>
          <p className="text-sm text-muted-foreground">
            {current.running ? "Listening at " : "MCP address "}
            <code className="font-mono text-xs">{current.url}</code>
          </p>
          <fieldset className="grid gap-3" disabled={saving}>
            <legend className="sr-only">Local agent configurations</legend>
            <label className="flex items-start gap-3">
              <Checkbox className="mt-0.5" checked={manual} onCheckedChange={setManualChoice} />
              <span className="text-sm font-medium">Allow manual MCP configuration</span>
            </label>
            {current.agents.map((agent) => (
              <label key={agent.id} className="flex items-start gap-3">
                <Checkbox
                  className="mt-0.5"
                  checked={active.includes(agent.id)}
                  onCheckedChange={(checked) => setSelected(checked ? [...active, agent.id] : active.filter((id) => id !== agent.id))}
                />
                <span className="min-w-0">
                  <span className="block text-sm font-medium">{agent.name}</span>
                  <span className="block break-all font-mono text-xs text-muted-foreground">{agent.path}</span>
                  {agent.problem && <span className="block text-xs text-destructive">{agent.problem}</span>}
                </span>
              </label>
            ))}
          </fieldset>
          <div className="flex flex-wrap gap-2">
            <Button type="button" disabled={saving} onClick={() => void save()}>
              {saving ? "Saving…" : "Save local agent connections"}
            </Button>
            {current.running && current.manual && (
              <Button type="button" variant="outline" onClick={() => void copyToken()}>
                Copy bearer token
              </Button>
            )}
          </div>
        </>
      ) : (
        !status.error && <InlineStatus text="Checking local agent configurations…" busy />
      )}
    </div>
  );
}
