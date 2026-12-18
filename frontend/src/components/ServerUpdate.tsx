import { useState } from "react";
import { ArrowUpCircle, CheckCircle2, Circle, Loader2, XCircle } from "lucide-react";
import type { ConnectionState } from "@/lib/api";
import { useUpdateDismissal } from "@/lib/appUpdates";
import { closeServerUpdate, updateServer, useServerUpdate } from "@/lib/serverUpdate";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Surface } from "@/components/ui/surface";
import { InstallApp } from "./AppUpdate";
import { ReleaseNotes, ReleasePreview } from "./ReleaseNotes";
import { RailNotice } from "./RailNotice";
import { ServerConnectionTrigger } from "./ServerConnection";
import { VersionChange } from "./VersionChange";

type Update = NonNullable<ConnectionState["update"]>;

function updateRange(update: Update) {
  const { appVersion, serverVersion, updateApp, releaseUrl } = update;
  return {
    from: updateApp ? appVersion : serverVersion,
    to: updateApp ? serverVersion : appVersion,
    url: releaseUrl ?? "",
  };
}

function UpdateVersions({ update }: { update: Update }) {
  const { from, to } = updateRange(update);
  return (
    <VersionChange
      from={{ label: update.updateApp ? "This app" : "Server", value: from || "unknown" }}
      to={{ label: update.updateApp ? "Server" : "This app", value: to || "unknown" }}
    />
  );
}

export function UpdateServerButton({ local, size, onStart = () => void updateServer() }: { local: boolean; size?: "sm"; onStart?: () => void }) {
  const { running } = useServerUpdate();
  return (
    <Button size={size} onClick={running ? () => void updateServer() : onStart}>
      {running && <Loader2 className="animate-spin" aria-hidden="true" />}
      {running ? "Updating…" : local ? "Restart server" : "Update server"}
    </Button>
  );
}

/** Stands in for the workspace while the server's API differs from this app's, until one of them is updated. */
export function ServerUpdate({ state, update }: { state: ConnectionState; update: Update }) {
  const remote = state.target.transport !== "local";
  const range = update.releaseUrl ? updateRange(update) : undefined;
  const versions = <UpdateVersions update={update} />;

  return (
    <div className="server-update-page">
      <Surface render={<section />} className="server-update" aria-labelledby="server-update-heading">
        <header className="server-update-header">
          <span className="server-update-icon" aria-hidden="true"><ArrowUpCircle size={22} /></span>
          <div className="min-w-0">
            <h1 id="server-update-heading" className="server-update-title">{update.updateApp ? "Update this app" : "Update the server"}</h1>
            <span className="server-update-badge" title={state.label}>{remote ? state.label : "This computer"}</span>
          </div>
        </header>
        {update.updateApp ? (
          <>
            <p className="text-sm">The server runs a newer version. Update this app to {update.serverVersion} to connect to it.</p>
            {versions}
            <InstallApp range={updateRange(update)} />
          </>
        ) : (
          <>
            <p className="text-sm">The server needs an update before you can connect.</p>
            {versions}
            <p className="text-xs text-muted-foreground">
              {state.restartPending
                ? "Jobs are running on it. It restarts with this app’s version by itself once they finish."
                : !remote
                ? "Updating stops it so this app can start its own. Jobs must have finished first."
                : update.source
                  ? <>Updating builds the server from <code className="[overflow-wrap:anywhere]">{update.source}</code>, installs it there and restarts it.</>
                  : "Updating installs this app’s version of the server there and restarts it. Jobs must have finished first."}
            </p>
            {range && <ReleaseNotes range={range} />}
            {!update.automatic && <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{update.manual}</p>}
          </>
        )}
        <div className="server-update-actions">
          {!update.updateApp && update.automatic && !state.restartPending && <UpdateServerButton local={!remote} onStart={() => void updateServer(range)} />}
          <ServerConnectionTrigger state={state}>Use another server</ServerConnectionTrigger>
        </div>
      </Surface>
    </div>
  );
}

export function ServerVersionNotice({ state }: { state: ConnectionState }) {
  const update = state.update;
  const [dismissed, dismiss] = useUpdateDismissal(`server-update-dismissed:${state.target.id}`);
  const [open, setOpen] = useState(false);
  if (!update || update.required) return null;
  const pair = `${update.appVersion} ${update.serverVersion}`;
  if (dismissed === pair) return null;
  return (
    <RailNotice icon={<ArrowUpCircle size={14} />} title={update.updateApp ? "Server is newer" : "Server is older"}
      detail={<ReleasePreview range={updateRange(update)}>{`App ${update.appVersion}, ${state.label} ${update.serverVersion}`}</ReleasePreview>} dismissLabel="Dismiss the version notice" onDismiss={() => dismiss(pair)}>
      {update.updateApp ? (
        <Dialog open={open} onOpenChange={setOpen}>
          <Button size="sm" onClick={() => setOpen(true)}>Update app…</Button>
          <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Update this app</DialogTitle>
              <DialogDescription>{state.label} runs a newer version. Update this app to match it; it restarts on the new version.</DialogDescription>
            </DialogHeader>
            <UpdateVersions update={update} />
            <InstallApp range={updateRange(update)} />
          </DialogContent>
        </Dialog>
      ) : (
        <UpdateServerButton local={false} size="sm" onStart={() => void updateServer(updateRange(update))} />
      )}
    </RailNotice>
  );
}

const stepIcons = { pending: Circle, running: Loader2, done: CheckCircle2, failed: XCircle };
const stepStates = { pending: "Waiting", running: "In progress", done: "Done", failed: "Failed" };

type Step = NonNullable<ReturnType<typeof useServerUpdate>["progress"]>["steps"][number];

function UpdateStep({ step, blockedByJobs }: { step: Step; blockedByJobs?: string }) {
  const state = step.state as keyof typeof stepIcons;
  const Icon = stepIcons[state];
  return (
    <li className="update-step" data-state={state}>
      <Icon size={16} className={state === "running" ? "update-step-icon animate-spin" : "update-step-icon"} aria-hidden="true" />
      <div className="update-step-text">
        <span className="update-step-label">{step.label}<span className="sr-only">: {stepStates[state]}</span></span>
        {state === "failed" && blockedByJobs ? (
          <span role="alert" className="update-step-detail">
            Jobs are running on {blockedByJobs}, so it can’t be updated yet. Wait for them to finish, or cancel them, then try again.
          </span>
        ) : step.detail && <span className="update-step-detail">{step.detail}</span>}
      </div>
    </li>
  );
}

/**
 * Shows each step of a server update as it happens, which step failed and
 * why, and Try again. It stays over the app while the app reconnects.
 */
export function ServerUpdateDialog() {
  const { open, running, progress, error, reload, range } = useServerUpdate();
  const done = !running && !error && !!progress;
  // A failed step says why itself; anything else that went wrong says it here.
  const unexplained = error && !progress?.steps.some((s) => s.state === "failed");
  return (
    <Dialog open={open} onOpenChange={(next) => { if (!next) closeServerUpdate(); }}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{done ? "Server updated" : error ? "The server wasn’t updated" : "Updating the server"}</DialogTitle>
          <DialogDescription>
            {!progress ? (error ? "The update couldn’t start." : "Starting…") : done ? `${progress.server} now runs ${progress.version}.` : `${progress.server} to ${progress.version}`}
          </DialogDescription>
        </DialogHeader>
        {progress && (
          <ol className="update-steps" aria-label="Steps">
            {progress.steps.map((step) => (
              <UpdateStep key={step.label} step={step} blockedByJobs={progress.jobsRunning ? progress.server : undefined} />
            ))}
          </ol>
        )}
        {unexplained && <p role="alert" className="update-steps-alert">{error}</p>}
        {range && <ReleaseNotes range={range} />}
        <DialogFooter>
          <Button variant="outline" onClick={closeServerUpdate}>{running ? "Hide" : reload ? "Reload the page" : done ? "Done" : "Close"}</Button>
          {error && !reload && <Button onClick={() => void updateServer(range)}>Try again</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
