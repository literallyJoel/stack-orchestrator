import { useState } from "react";
import { can, openDialog, pruneDocker, useDiskUsage, useWatchJob } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Checkbox } from "/sdk/bandstand/checkbox.js";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "/sdk/bandstand/table.js";
import { ago, formatBytes } from "@stack-orchestrator/plugin-ui/format.js";
import { Empty, Loaded, Waiting } from "./parts.jsx";

const kinds = [
  ["Images", "images"],
  ["Containers", "containers"],
  ["Volumes", "volumes"],
  ["Build cache", "buildCache"],
];

export const canCleanUp = () => can("StatsService.PruneDocker");

export function openCleanUp() {
  return openDialog((close) => <CleanUp close={close} />, {
    title: "Clean up Docker",
    description: "Removes what Docker keeps on the server that nothing uses. The output is in the jobs panel.",
  });
}

// Docker reports named and anonymous volumes together. Only anonymous volumes
// can be pruned, so they aren't included in the estimate.
function removalPlan({ containers, images, buildCache }) {
  return [
    { name: "Stopped containers", count: containers.count - containers.active, bytes: containers.reclaimableBytes },
    { name: "Networks no container uses" },
    { name: "Images no container uses", count: images.count - images.active, bytes: images.reclaimableBytes },
    { name: "Build cache nothing uses", bytes: buildCache.reclaimableBytes },
  ];
}

function Removed({ name, count, bytes }) {
  return (
    <li className="flex justify-between gap-3">
      <span>{name}{count !== undefined && <span className="text-muted-foreground"> ({count})</span>}</span>
      {bytes !== undefined && <span className="whitespace-nowrap tabular-nums">{formatBytes(bytes)}</span>}
    </li>
  );
}

function CleanUp({ close }) {
  const usage = useDiskUsage();
  const watchJob = useWatchJob();
  const [volumes, setVolumes] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!usage) return <Waiting value={usage} />;

  const plan = removalPlan(usage);
  const frees = plan.reduce((total, item) => total + (item.bytes ?? 0), 0);
  const start = async () => {
    setBusy(true);
    setError("");
    try {
      const job = await pruneDocker(volumes);
      watchJob(job.id, { title: "Clean up Docker", description: "Removed what Docker kept that nothing used" });
      close();
    } catch (e) {
      setError(e.message);
      setBusy(false);
    }
  };
  return (
    <div className="grid gap-3 text-sm">
      <ul aria-label="What is removed" className="m-0 grid list-none gap-1 p-0">
        {plan.map((item) => <Removed key={item.name} {...item} />)}
      </ul>
      <p className="m-0 font-medium">Docker estimates {formatBytes(frees)} can be reclaimed without volumes.</p>
      <p className="m-0 text-muted-foreground">
        Stopped stacks lose their containers. Docker can also remove images those containers still use,
        so the actual amount may be higher. Starting the stack again may require pulling or rebuilding images.
      </p>
      <label className="flex items-start gap-2">
        <Checkbox checked={volumes} onCheckedChange={setVolumes} />
        <span>
          Also remove anonymous volumes no container uses
          <span className="block text-xs text-muted-foreground">
            This permanently deletes their data, including anonymous volumes attached to containers removed
            during cleanup. Named volumes are kept. Docker counts both kinds together, so the extra space
            cannot be estimated separately.
          </span>
        </span>
      </label>
      {error && <p role="alert" className="m-0 text-destructive">{error}</p>}
      <div className="flex justify-end gap-2">
        <Button variant="outline" onClick={() => close()}>Cancel</Button>
        <Button variant="destructive" disabled={busy} onClick={() => void start()}>
          {busy ? "Starting…" : `Clean up${volumes ? " with volumes" : ""}`}
        </Button>
      </div>
    </div>
  );
}

/** What Docker keeps on the server's disk, how much of it nothing uses, and, for admins, a way to free it. */
export function DiskCard() {
  const usage = useDiskUsage();
  const action = usage && canCleanUp() && (
    <Button size="sm" variant="outline" onClick={() => void openCleanUp()}>Clean up…</Button>
  );
  return (
    <Loaded title="Docker disk use" value={usage} action={action}>
      {usage === null ? (
        <Empty>Not measured yet. The server measures Docker's disk use every 10 minutes.</Empty>
      ) : usage && (
        <div className="dashboard-list grid gap-2 tabular-nums">
          <div className="flex min-h-5 items-center justify-between gap-2">
            <span>Used by Docker</span><span className="font-semibold">{formatBytes(usage.totalBytes)}</span>
          </div>
          <div className="flex min-h-5 items-center justify-between gap-2">
            <span>Reclaimable</span><span className="font-semibold">{formatBytes(usage.reclaimableBytes)}</span>
          </div>
          <details className="min-w-0">
            <summary className="min-h-5 cursor-pointer rounded-sm font-medium hover:underline">
              Breakdown
              {usage.time && <span className="float-right font-normal text-muted-foreground">Measured {ago(usage.time)}.</span>}
            </summary>
            <div className="pt-2">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>What</TableHead>
                    <TableHead className="text-right">Size</TableHead>
                    <TableHead className="text-right">Reclaimable</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {kinds.map(([name, key]) => {
                    const kind = usage[key];
                    return (
                      <TableRow key={key}>
                        <TableCell>
                          <div className="flex flex-wrap items-center gap-x-2">
                            <span className="font-medium">{name}</span>
                            <span className="text-muted-foreground">{kind.count} total, {kind.active} in use</span>
                          </div>
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-right tabular-nums">{formatBytes(kind.sizeBytes)}</TableCell>
                        <TableCell className="whitespace-nowrap text-right tabular-nums">{formatBytes(kind.reclaimableBytes)}</TableCell>
                      </TableRow>
                    );
                  })}
                  <TableRow className="border-t-2 border-outline">
                    <TableCell className="font-semibold">Total</TableCell>
                    <TableCell className="whitespace-nowrap text-right font-semibold tabular-nums">{formatBytes(usage.totalBytes)}</TableCell>
                    <TableCell className="whitespace-nowrap text-right font-semibold tabular-nums">{formatBytes(usage.reclaimableBytes)}</TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </details>
        </div>
      )}
    </Loaded>
  );
}
