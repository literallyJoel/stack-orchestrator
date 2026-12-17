import { useState } from "react";
import { ArrowRight, ArrowUpCircle, Loader2 } from "lucide-react";
import { connectionApi, type ConnectionState } from "@/lib/api";
import { errorMessage } from "@/lib/format";
import { Button } from "@/components/ui/button";
import { Surface } from "@/components/ui/surface";
import { ServerConnectionTrigger } from "./ServerConnection";

type Update = NonNullable<ConnectionState["update"]>;

function Version({ label, value }: { label: string; value: string }) {
  return (
    <div className="server-update-version">
      <dt>{label}</dt>
      <dd title={value}>{value}</dd>
    </div>
  );
}

/** Stands in for the workspace while the server runs another build than this app. */
export function ServerUpdate({ state, update }: { state: ConnectionState; update: Update }) {
  const [updating, setUpdating] = useState(false);
  const [error, setError] = useState<string>();
  const remote = state.target.transport !== "local";
  const run = async () => {
    setUpdating(true);
    setError(undefined);
    try {
      await connectionApi.updateServer();
    } catch (failure) {
      setError(errorMessage(failure));
    } finally {
      setUpdating(false);
    }
  };

  return (
    <div className="server-update-page">
      <Surface render={<section />} className="server-update" aria-labelledby="server-update-heading">
        <header className="server-update-header">
          <span className="server-update-icon" aria-hidden="true"><ArrowUpCircle size={22} /></span>
          <div className="min-w-0">
            <h1 id="server-update-heading" className="server-update-title">Update the server</h1>
            <span className="server-update-badge" title={state.label}>{remote ? state.label : "This computer"}</span>
          </div>
        </header>
        <p className="text-sm">The server needs an update before you can connect.</p>
        <dl className="server-update-versions">
          <Version label="This app" value={update.appVersion} />
          <ArrowRight className="server-update-arrow" size={16} aria-label="differs from" role="img" />
          <Version label="Server" value={update.serverVersion || "unknown"} />
        </dl>
        <p className="text-xs text-muted-foreground">
          {!remote
            ? "Updating stops it so this app can start its own. Jobs must have finished first."
            : update.source
              ? <>Updating builds the server from <code className="[overflow-wrap:anywhere]">{update.source}</code>, installs it there and restarts it.</>
              : "Updating installs this app's release of the server there and restarts it."}
        </p>
        {!update.automatic && <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{update.manual}</p>}
        {error && <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">{error}</p>}
        <div className="server-update-actions">
          {update.automatic && (
            <Button disabled={updating} onClick={() => void run()}>
              {updating && <Loader2 className="animate-spin" aria-hidden="true" />}
              {updating ? "Updating…" : remote ? "Update server" : "Restart server"}
            </Button>
          )}
          <ServerConnectionTrigger state={state}>Use another server</ServerConnectionTrigger>
        </div>
      </Surface>
    </div>
  );
}
