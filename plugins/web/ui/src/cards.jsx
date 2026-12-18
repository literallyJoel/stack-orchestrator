import { useJobs, useStatsHistory } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { formatBytes, percent } from "@stack-orchestrator/plugin-ui/format.js";
import { Empty, Loaded, Panel } from "./parts.jsx";

function Meter({ label, value, detail }) {
  return (
    <div className="col-span-full grid min-h-5 grid-cols-subgrid items-center gap-y-1">
      <span className="font-medium">{label}</span>
      <div role="meter" aria-label={label} aria-valuenow={Math.round(value)} aria-valuemin={0} aria-valuemax={100}
        className="h-1.5 rounded-full bg-muted">
        <div className="h-full rounded-full bg-primary" style={{ width: `${Math.min(value, 100)}%` }} />
      </div>
      <span className="dashboard-meter-detail text-right text-balance text-muted-foreground">{detail}</span>
      <span className="text-right font-semibold">{percent(value)}</span>
    </div>
  );
}

const share = (used, total) => (total > 0 ? (used / total) * 100 : 0);

// Background host samples continue even when Docker blocks live snapshots.
export function MonitoredHost() {
  const history = useStatsHistory(60);
  const index = history?.host.cpuPercent.findLastIndex((value) => value != null);
  if (index === undefined) return <HostCard />;
  if (index < 0) return <Panel title="Host"><Empty>No recent host measurements.</Empty></Panel>;
  return <HostCard host={{
    cpuPercent: history.host.cpuPercent[index],
    memoryUsedBytes: history.host.memoryUsedBytes[index],
    memoryTotalBytes: history.hostMemoryTotalBytes,
    diskUsedBytes: history.host.diskUsedBytes[index],
    diskTotalBytes: history.hostDiskTotalBytes,
  }} />;
}

export function HostCard({ host }) {
  return (
    <Loaded title="Host" value={host} text="Waiting for the first measurements…">
      {host && (
        <div className="dashboard-list dashboard-meters grid gap-2 tabular-nums">
          <Meter label="CPU" value={host.cpuPercent} />
          <Meter label="Memory" value={share(host.memoryUsedBytes, host.memoryTotalBytes)}
            detail={`${formatBytes(host.memoryUsedBytes)} of ${formatBytes(host.memoryTotalBytes)}`} />
          <Meter label="Disk" value={share(host.diskUsedBytes, host.diskTotalBytes)}
            detail={`${formatBytes(host.diskUsedBytes)} of ${formatBytes(host.diskTotalBytes)}`} />
        </div>
      )}
    </Loaded>
  );
}

const jobTones = { running: "teal", succeeded: "positive", failed: "destructive", cancelled: "neutral" };

export function JobsCard() {
  const recent = useJobs().toSorted((a, b) => b.startedAt.localeCompare(a.startedAt)).slice(0, 5);
  return (
    <Panel title="Recent jobs">
      {recent.length === 0 ? (
        <Empty>No jobs yet.</Empty>
      ) : (
        <ul className="dashboard-list grid grid-cols-1 gap-2">
          {recent.map((job) => (
            <li key={job.id} className="flex items-center justify-between gap-2">
              <span className="truncate" title={job.title}>{job.title}</span>
              <StatusBadge tone={jobTones[job.status]}>{job.status}</StatusBadge>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}
