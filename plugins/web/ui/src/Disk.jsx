import { useDiskUsage } from "@stack-orchestrator/ui-sdk";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "/sdk/bandstand/table.js";
import { ago, formatBytes } from "@stack-orchestrator/plugin-ui/format.js";
import { Empty, Loaded, mono } from "./parts.jsx";

const kinds = [
  ["Images", "images"],
  ["Containers", "containers"],
  ["Volumes", "volumes"],
  ["Build cache", "buildCache"],
];

/** What Docker keeps on the server's disk, and how much of it nothing uses. */
export function DiskCard() {
  const usage = useDiskUsage();
  return (
    <Loaded title="Docker disk use" value={usage}>
      {usage === null ? (
        <Empty>Not measured yet. The server measures Docker's disk use every 10 minutes.</Empty>
      ) : usage && (
        <>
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
                      <div className="font-medium">{name}</div>
                      <div className="text-muted-foreground">{kind.count} total, {kind.active} in use</div>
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
          <p className="m-0 text-muted-foreground">
            To free what is reclaimable, run <span className={mono}>docker system prune</span> on the server.
            Add <span className={mono}>--volumes</span> to include unused volumes.
            {usage.time && ` Measured ${ago(usage.time)}.`}
          </p>
        </>
      )}
    </Loaded>
  );
}
