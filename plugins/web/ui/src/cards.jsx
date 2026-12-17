import { useJobs } from "@stack-orchestrator/ui-sdk";
import { StatusBadge } from "/sdk/bandstand/status-badge.js";
import { formatBytes, percent } from "@stack-orchestrator/plugin-ui/format.js";
import { Empty, Loaded, Panel } from "./parts.jsx";

function Meter({ label, value, detail }) {
  return (
    <div className="grid gap-1">
      <div className="flex justify-between">
        <span>{label}</span>
        <span className="text-muted-foreground">{detail ?? percent(value)}</span>
      </div>
      <div role="meter" aria-label={label} aria-valuenow={Math.round(value)} aria-valuemin={0} aria-valuemax={100}
        className="h-2 rounded-full bg-muted">
        <div className="h-full rounded-full bg-primary" style={{ width: `${Math.min(value, 100)}%` }} />
      </div>
    </div>
  );
}

const share = (used, total) => (total > 0 ? (used / total) * 100 : 0);

export function HostCard({ host }) {
  return (
    <Loaded title="Host" value={host} text="Waiting for the first measurements…">
      {host && (
        <>
          <Meter label="CPU" value={host.cpuPercent} />
          <Meter label="Memory" value={share(host.memoryUsedBytes, host.memoryTotalBytes)}
            detail={`${formatBytes(host.memoryUsedBytes)} of ${formatBytes(host.memoryTotalBytes)}`} />
          <Meter label="Disk" value={share(host.diskUsedBytes, host.diskTotalBytes)}
            detail={`${formatBytes(host.diskUsedBytes)} of ${formatBytes(host.diskTotalBytes)}`} />
        </>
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
        <ul className="grid gap-2">
          {recent.map((job) => (
            <li key={job.id} className="flex items-center justify-between gap-2">
              <span className="truncate">{job.title}</span>
              <StatusBadge tone={jobTones[job.status]}>{job.status}</StatusBadge>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}
