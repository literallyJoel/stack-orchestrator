import { useContext, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { Activity, Check, ChevronRight, CircleAlert, CircleMinus, Copy, List, Search, Square, Terminal, TextWrap } from "lucide-react";
import { can, copyText } from "@/lib/host";
import { toast } from "sonner";
import { api, type JobInfo, type JobStatus } from "@/lib/api";
import { JobsContext, useJobOutput } from "@/lib/inlineJob";
import { useActions } from "@/lib/actions";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { StatusBadge, type StatusTone } from "@/components/ui/status-badge";
import { Surface } from "@/components/ui/surface";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

const statusInfo = {
  running: { label: "Running", icon: Activity, tone: "sun" },
  failed: { label: "Failed", icon: CircleAlert, tone: "pink" },
  succeeded: { label: "Succeeded", icon: Check, tone: "teal" },
  cancelled: { label: "Cancelled", icon: CircleMinus, tone: "neutral" },
} satisfies Record<JobStatus, { label: string; icon: typeof Activity; tone: StatusTone }>;

type JobFilter = "all" | JobStatus;
const filterInfo = { all: { label: "All jobs", icon: List }, ...statusInfo };
const filters = Object.keys(filterInfo) as JobFilter[];
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

export default function JobsPanel({ selectedId, onSelect }: {
  selectedId: string | null;
  onSelect: (id: string) => void;
}) {
  const jobs = useContext(JobsContext);
  const [filter, setFilter] = useState<JobFilter>("all");
  const [query, setQuery] = useState("");
  const sideBySide = useMediaQuery(widePanelQuery);

  const needle = query.trim().toLowerCase();
  const counts: Record<JobFilter, number> = { all: jobs.length, running: 0, failed: 0, succeeded: 0, cancelled: 0 };
  for (const job of jobs) counts[job.status]++;

  const visible = jobs
    .filter((job) => (filter === "all" || job.status === filter) &&
      [job.title, job.error ?? ""].some((text) => text.toLowerCase().includes(needle)))
    .sort((a, b) => Date.parse(b.startedAt) - Date.parse(a.startedAt));
  const running = visible.filter((job) => job.status === "running");
  const history = visible.filter((job) => job.status !== "running");
  const groups = [{ title: "Running", jobs: running }, { title: "History", jobs: history }].filter((group) => group.jobs.length > 0);
  const selected = visible.find((job) => job.id === selectedId) ?? running[0] ?? history[0];
  const details = selected && <JobDetails key={selected.id} job={selected} />;

  return (
    <div className="jobs-workspace">
      <Surface render={<section />} className="jobs-overview" aria-labelledby="jobs-heading">
        <header className="jobs-heading">
          <span className="jobs-mark" aria-hidden="true"><Activity size={24} /></span>
          <h1 className="page-title" id="jobs-heading">Jobs</h1>
        </header>
        {jobs.length > 0 && (
          <div className="job-filters" role="group" aria-label="Filter jobs by status">
            {filters.map((status) => {
              const { label, icon: Icon } = filterInfo[status];
              return (
                <button key={status} className="job-filter" type="button" data-status={status} aria-pressed={filter === status}
                  onClick={() => setFilter(status)}>
                  <span className="job-filter-label"><Icon size={15} aria-hidden="true" />{label}</span>
                  <span className="job-filter-count">{counts[status]}</span>
                </button>
              );
            })}
          </div>
        )}
      </Surface>

      {jobs.length === 0 ? (
        <Surface render={<section />} className="jobs-empty">
          <Terminal size={22} aria-hidden="true" />
          <div>
            <h2 className="font-bold">No jobs yet</h2>
            <p className="text-sm text-muted-foreground">Operations from Stack, Checks, Overlays and Repos will appear here.</p>
          </div>
        </Surface>
      ) : (
        <div className="jobs-browser">
          <Surface render={<section />} className="job-queue" aria-labelledby="job-queue-heading">
            <header className="job-queue-heading">
              <div className="flex flex-wrap items-baseline gap-x-2">
                <h2 className="section-title" id="job-queue-heading">Activity</h2>
                <span className="text-xs text-muted-foreground">{visible.length} of {jobs.length}</span>
              </div>
              <label className="service-search">
                <span className="sr-only">Search jobs</span>
                <Search size={16} aria-hidden="true" />
                <Input type="search" placeholder="Find job or error" value={query} onChange={(event) => setQuery(event.target.value)} />
              </label>
            </header>
            {visible.length === 0 ? (
              <p className="p-4 text-sm text-muted-foreground">No jobs match this filter.</p>
            ) : (
              <ul className="job-queue-list" role="list">
                {groups.flatMap((group) => [
                  <li key={group.title}><h3 className="job-group-heading">{group.title}<span>{group.jobs.length}</span></h3></li>,
                  ...group.jobs.map((job) => {
                    const isSelected = selected?.id === job.id;
                    return (
                      <li key={job.id}>
                        <button type="button" className="job-list-item" data-status={job.status} aria-pressed={isSelected} onClick={() => onSelect(job.id)}>
                          <span className="job-list-title">{job.title}</span>
                          <span className="job-list-meta">
                            <JobStatusBadge status={job.status} />
                            <JobTime value={job.startedAt} />
                          </span>
                          <ChevronRight className="job-list-arrow" size={16} aria-hidden="true" />
                        </button>
                        {!sideBySide && isSelected && details}
                      </li>
                    );
                  }),
                ])}
              </ul>
            )}
          </Surface>
          {sideBySide && details}
        </div>
      )}
    </div>
  );
}

function JobStatusBadge({ status }: { status: JobStatus }) {
  const { label, icon: Icon, tone } = statusInfo[status];
  return <StatusBadge tone={tone}><Icon aria-hidden="true" />{label}</StatusBadge>;
}

function JobTime({ value }: { value: string }) {
  const timestamp = Date.parse(value);
  return Number.isFinite(timestamp) ? <time dateTime={value}>{dateTime.format(timestamp)}</time> : <>—</>;
}

function JobTiming({ job, running }: { job: JobInfo; running: boolean }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [running]);
  const started = Date.parse(job.startedAt);
  const seconds = Math.max(0, Math.floor(((running ? now : Date.parse(job.endedAt)) - started) / 1000));
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor(seconds / 60) % 60;
  const duration = !Number.isFinite(seconds) ? "—" : hours > 0 ? `${hours}h ${minutes}m` : minutes > 0 ? `${minutes}m ${seconds % 60}s` : `${seconds}s`;
  return (
    <dl className="job-times">
      <div><dt>Started</dt><dd><JobTime value={job.startedAt} /></dd></div>
      {!running && <div><dt>Finished</dt><dd><JobTime value={job.endedAt} /></dd></div>}
      <div><dt>{running ? "Elapsed" : "Duration"}</dt><dd>{duration}</dd></div>
    </dl>
  );
}

function JobDetails({ job }: { job: JobInfo }) {
  const { perform } = useActions();
  const running = job.status === "running";
  const [cancelling, setCancelling] = useState(false);
  return (
    <Surface render={<section />} className="job-detail" aria-label="Selected job" data-status={job.status}>
      <header className="job-detail-header">
        <div className="job-detail-heading">
          <h2 className="section-title">{job.title}</h2>
          <JobStatusBadge status={job.status} />
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <JobTiming job={job} running={running} />
          {running && can("JobService.Cancel") && (
            <Button size="sm" variant="outline" disabled={cancelling} onClick={async () => {
              setCancelling(true);
              if (!await perform(api.cancelJob(job.id))) setCancelling(false);
            }}>
              <Square aria-hidden="true" />{cancelling ? "Cancelling…" : "Cancel job"}
            </Button>
          )}
        </div>
        {job.error && <p className="job-error"><CircleAlert size={16} aria-hidden="true" />{job.error}</p>}
      </header>
      <JobOutput jobId={job.id} running={running} />
    </Surface>
  );
}

function JobOutput({ jobId, running }: { jobId: string; running: boolean }) {
  const lines = useJobOutput(jobId, running);
  const output = useRef<HTMLPreElement>(null);
  const outputId = useId();
  const [following, setFollowing] = useState(running);
  const [wrap, setWrap] = useState(true);
  const text = lines.join("\n");

  useLayoutEffect(() => {
    const console = output.current;
    if (console && following) console.scrollTop = console.scrollHeight;
  }, [text, following, wrap]);

  const copy = async () => {
    try {
      await copyText(text);
      toast.success("Job output copied");
    } catch {
      toast.error("Could not copy job output");
    }
  };

  return (
    <div className="job-output">
      <div className="job-output-toolbar">
        <h3><Terminal size={16} aria-hidden="true" />Output</h3>
        <div role="group" aria-label="Output controls" className="job-output-actions">
          {running && <Button size="sm" variant="outline" aria-pressed={following} aria-controls={outputId} onClick={() => setFollowing((value) => !value)}>Follow live</Button>}
          <Button size="sm" variant="outline" aria-pressed={wrap} aria-controls={outputId} onClick={() => setWrap((value) => !value)}>
            <TextWrap aria-hidden="true" />Wrap lines
          </Button>
          <Button size="sm" variant="outline" disabled={lines.length === 0} onClick={copy}>
            <Copy aria-hidden="true" />Copy output
          </Button>
        </div>
      </div>
      <pre
        ref={output}
        id={outputId}
        className="job-console"
        data-wrap={wrap}
        aria-label="Job output"
        tabIndex={0}
        onScroll={(event) => {
          const { scrollHeight, scrollTop, clientHeight } = event.currentTarget;
          if (following && scrollHeight - scrollTop - clientHeight >= 24) setFollowing(false);
        }}
      >
        {lines.length > 0 ? text : running ? "Waiting for output…" : "No output."}
      </pre>
    </div>
  );
}
