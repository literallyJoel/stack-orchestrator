import { useHealth } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "/sdk/bandstand/table.js";
import { ago, duration, formatBytes, percent, plural, toMs } from "@stack-orchestrator/plugin-ui/format.js";
import { useNow } from "./hooks.js";
import { Empty, Loaded } from "./parts.jsx";

// The server's own rule for a restart loop (internal/attention): restarting now,
// or restarted 3 times and up for less than 10 minutes.
const loopRestarts = 3;
const loopWindowMs = 10 * 60_000;

export function inRestartLoop(health, now = Date.now()) {
  if (!health) return false;
  if (health.state === "restarting") return true;
  const started = toMs(health.startedAt);
  return health.state === "running" && health.restarts >= loopRestarts && started !== undefined && now - started < loopWindowMs;
}

// Hidden where the card is narrower than 48rem, which is when the table would scroll sideways in display mode.
const networkColumn = "hidden @3xl:table-cell";

const stateTones = { running: "positive", restarting: "destructive", dead: "destructive", removing: "neutral", paused: "neutral", created: "neutral" };

function stateTone(health) {
  if (health.state === "exited") return health.exitCode === 0 ? "neutral" : "destructive";
  return stateTones[health.state] ?? "neutral";
}

const healthTones = { healthy: "positive", unhealthy: "destructive", starting: "warning" };

/** Each container of the stack: how it is doing (state, health check, uptime, restarts, last exit) beside what it uses. */
export function ServicesCard({ containers }) {
  const health = useHealth();
  const now = useNow();
  // Health lists every container, stats only those that run. A container that just started may be in one and not yet the other.
  const stats = new Map((containers ?? []).map((c) => [c.container, c]));
  const known = new Set((health ?? []).map((h) => h.container));
  const rows = [
    ...(health ?? []).map((h) => ({ key: h.container, service: h.service, health: h, stats: stats.get(h.container) })),
    ...(containers ?? []).filter((c) => !known.has(c.container)).map((c) => ({ key: c.container, service: c.service, stats: c })),
  ];
  const ready = health !== undefined || containers !== undefined;
  const running = rows.filter((r) => (r.health ? r.health.state === "running" : true)).length;
  const looping = rows.filter((r) => inRestartLoop(r.health, now)).length;
  const unhealthy = rows.filter((r) => r.health?.health === "unhealthy").length;

  return (
    <Loaded title="Services" value={ready ? rows : undefined} text="Waiting for the first measurements…">
      {rows.length === 0 ? (
        <Empty>No containers yet. Start the stack and they will appear here.</Empty>
      ) : (
        <>
          <p className="m-0 text-muted-foreground" data-summary>
            {running} of {plural(rows.length, "container")} running
            {unhealthy > 0 && ` · ${unhealthy} unhealthy`}
            {looping > 0 && ` · ${looping} restarting in a loop`}
          </p>
          {/* The table drops its Network column where the card is narrow, in rem so display mode's larger type counts: its width is a card's, not the screen's. */}
          <div className="@container">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Service</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Uptime</TableHead>
                  <TableHead>CPU</TableHead>
                  <TableHead>Memory</TableHead>
                  <TableHead className={networkColumn}>Network</TableHead>
                  <TableHead>Restarts</TableHead>
                  <TableHead>Last exit</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => <ServiceRow key={row.key} row={row} now={now} />)}
              </TableBody>
            </Table>
          </div>
        </>
      )}
    </Loaded>
  );
}

function ServiceRow({ row, now }) {
  const { health, stats } = row;
  const loop = inRestartLoop(health, now);
  const started = toMs(health?.startedAt);
  const running = health?.state === "running";
  return (
    <TableRow data-looping={loop ? "" : undefined} className={loop ? "bg-destructive/10" : undefined}>
      <TableCell className="font-medium">{row.service}</TableCell>
      <TableCell>
        <div className="flex flex-wrap gap-1">
          {health ? <StatusBadge tone={stateTone(health)}>{health.state}</StatusBadge> : <StatusBadge tone="positive">running</StatusBadge>}
          {health && healthTones[health.health] && <StatusBadge tone={healthTones[health.health]}>{health.health}</StatusBadge>}
          {loop && <StatusBadge tone="destructive">restart loop</StatusBadge>}
          {health?.oomKilled && <StatusBadge tone="destructive">out of memory</StatusBadge>}
        </div>
      </TableCell>
      <TableCell className="whitespace-nowrap tabular-nums">
        {running && started !== undefined ? duration(now - started) : health?.finishedAt ? `stopped ${ago(health.finishedAt, now)}` : "–"}
      </TableCell>
      <TableCell className="tabular-nums">{stats ? percent(stats.cpuPercent) : "–"}</TableCell>
      <TableCell className="whitespace-nowrap tabular-nums">{stats ? formatBytes(stats.memoryBytes) : "–"}</TableCell>
      <TableCell className={`${networkColumn} whitespace-nowrap tabular-nums`}>
        {stats ? <>↓{formatBytes(stats.networkInBytes)} ↑{formatBytes(stats.networkOutBytes)}</> : "–"}
      </TableCell>
      <TableCell className="whitespace-nowrap">
        {health ? (
          <>
            <span className="tabular-nums">{health.restarts}</span>
            {health.restarts > 0 && health.lastRestartAt && (
              <span className="text-muted-foreground"> · {ago(health.lastRestartAt, now)}</span>
            )}
          </>
        ) : (
          stats?.restarts ?? "–"
        )}
      </TableCell>
      <TableCell className="whitespace-nowrap tabular-nums">
        {health && (running ? (health.exitCode !== 0 ? `exit ${health.exitCode}` : "–") : `exit ${health.exitCode}`)}
      </TableCell>
    </TableRow>
  );
}
