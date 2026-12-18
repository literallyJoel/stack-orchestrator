import { useState } from "react";
import { ArrowUpCircle, CheckCircle2, Loader2, RefreshCw } from "lucide-react";
import { appUpdateApi, clientPluginApi } from "@/lib/api";
import { useAppUpdates, useUpdateDismissal } from "@/lib/appUpdates";
import { errorMessage } from "@/lib/format";
import { useAsync } from "@/lib/useAsync";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { UpdateRange } from "@/lib/releaseNotes";
import { ReleaseLink, ReleaseNotes, ReleasePreview } from "./ReleaseNotes";
import { RailNotice } from "./RailNotice";
import { VersionChange } from "./VersionChange";

function PluginWarnings({ version }: { version: string }) {
  const update = useAsync(() => clientPluginApi.appUpdate(version), version);
  // A check that failed, such as offline, knows nothing to warn about.
  if (!update.data) return null;
  return (
    <div role="status" className="grid gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 p-4 text-sm text-amber-700 dark:text-amber-400">
      <p className="font-bold">Stack Orchestrator {version} would stop these plugins from working</p>
      <ul className="grid gap-0.5" role="list">
        {(update.data.plugins ?? []).map((p) => (
          <li key={p.id}>{p.name}: {p.fix ? `update it to ${p.fix} before updating the app.` : "no version supports the new app yet, so wait before updating."}</li>
        ))}
      </ul>
    </div>
  );
}

export function InstallApp({ range }: { range: UpdateRange }) {
  const { to: version, url } = range;
  const [installing, setInstalling] = useState(false);
  const [error, setError] = useState<string>();
  const install = async () => {
    setInstalling(true);
    setError(undefined);
    try {
      // On success the app quits, and its new version starts.
      await appUpdateApi.install(version);
    } catch (e) {
      setError(errorMessage(e));
      setInstalling(false);
    }
  };
  return (
    <div className="grid gap-3">
      <ReleaseNotes range={range} />
      <PluginWarnings version={version} />
      {error && (
        <div role="alert" className="grid gap-1 rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive">
          <p className="[overflow-wrap:anywhere]">{error}</p>
          <ReleaseLink url={url}>Download {version} from its release page</ReleaseLink>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button disabled={installing} onClick={() => void install()}>
          {installing ? <Loader2 className="animate-spin" aria-hidden="true" /> : <ArrowUpCircle aria-hidden="true" />}
          {installing ? `Updating to ${version}…` : "Update and restart"}
        </Button>
        <span role="status" className="text-xs text-muted-foreground">
          {installing && "Downloading and checking the release. Stack Orchestrator restarts when it’s ready."}
        </span>
      </div>
    </div>
  );
}

export function AppUpdateNotice() {
  const [updates] = useAppUpdates();
  const [dismissed, dismiss] = useUpdateDismissal("app-update-dismissed");
  const [open, setOpen] = useState(false);
  if (!updates?.available || dismissed === updates.latest) return null;

  const range = { from: updates.version, to: updates.latest, url: updates.url };
  return (
    <RailNotice icon={<ArrowUpCircle size={14} />} title="App update"
      detail={<ReleasePreview range={range}>{`${updates.version} → ${updates.latest}`}</ReleasePreview>} dismissLabel={`Don’t remind me about ${updates.latest}`} onDismiss={() => dismiss(updates.latest)}>
      <Dialog open={open} onOpenChange={setOpen}>
        <Button size="sm" onClick={() => setOpen(true)}>Update…</Button>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Update Stack Orchestrator</DialogTitle>
            <DialogDescription>
              The app restarts on the new version.
            </DialogDescription>
          </DialogHeader>
          <VersionChange from={{ label: "This app", value: updates.version }} to={{ label: "Latest release", value: updates.latest }} />
          <InstallApp range={range} />
        </DialogContent>
      </Dialog>
    </RailNotice>
  );
}

export function AppUpdateSettings() {
  const [updates, setUpdates] = useAppUpdates();
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string>();
  if (!updates) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (updates.development) {
    return (
      <p className="text-sm text-muted-foreground">
        This is a development build (<code className="[overflow-wrap:anywhere]">{updates.version}</code>), which isn’t updated from releases.
        Build it again from its checkout to update it.
      </p>
    );
  }

  const check = async () => {
    setChecking(true);
    setError(undefined);
    try {
      setUpdates(await appUpdateApi.check());
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setChecking(false);
    }
  };
  return (
    <div className="grid gap-4">
      <VersionChange from={{ label: "This app", value: updates.version }} to={{ label: "Latest release", value: updates.latest || "Not checked yet" }} />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
        {updates.available ? (
          <span className="font-bold">{updates.latest} is available.</span>
        ) : updates.latest ? (
          <span className="inline-flex items-center gap-1.5"><CheckCircle2 size={16} className="text-positive" aria-hidden="true" />Stack Orchestrator is up to date.</span>
        ) : null}
        {!updates.available && updates.url && <ReleaseLink url={updates.url}>Release notes</ReleaseLink>}
        <Button size="sm" variant="outline" className="ms-auto" disabled={checking} onClick={() => void check()}>
          <RefreshCw className={checking ? "animate-spin" : undefined} aria-hidden="true" />
          {checking ? "Checking…" : "Check now"}
        </Button>
      </div>
      {error && <p role="alert" className="text-sm text-destructive [overflow-wrap:anywhere]">Couldn’t check for updates: {error}</p>}
      {updates.available && <InstallApp range={{ from: updates.version, to: updates.latest, url: updates.url }} />}
    </div>
  );
}
