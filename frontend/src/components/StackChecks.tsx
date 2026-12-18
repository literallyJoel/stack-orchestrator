import { useContext, useEffect, useId, useState } from "react";
import { can, onEvent } from "@/lib/host";
import { AlertCircle, AlertTriangle, Check, ChevronDown, ChevronRight, ClipboardCheck, Clock, ListChecks, Play, Search, Square, Terminal } from "lucide-react";
import { api, type CheckDefinition, type CheckReport, type Stack } from "@/lib/api";
import { useActions } from "@/lib/actions";
import { JobsContext, useInlineJob, useJobOutput } from "@/lib/inlineJob";
import { useAsync } from "@/lib/useAsync";
import { useMediaQuery, widePanelQuery } from "@/lib/useMediaQuery";
import { useTagBrowser, type TagPanelProps } from "@/lib/useTagBrowser";
import { ItemTags, TagBadges, TaggedList, TagFilters, tagIndent } from "./TagBrowser";
import { StatusBadge, type StatusTone } from "@/components/ui/status-badge";
import { cn } from "@/lib/utils";
import { Surface, surfaceClassName } from "@/components/ui/surface";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { ConfirmButton } from "./ConfirmButton";
import { CheckSettings } from "./CheckSettings";
import { InlineStatus } from "./InlineStatus";

type Finding = CheckReport["findings"][number];
type CheckStatus = Exclude<Finding["status"], "">;
type CheckResult = { definition: CheckDefinition; finding?: Finding; status: CheckStatus };
type ResultGroup = "attention" | "passed" | "pending";
type ResultFilter = ResultGroup | "all";

const statusInfo = {
  passed: { label: "Passed", icon: Check, tone: "positive" },
  warning: { label: "Warning", icon: AlertTriangle, tone: "warning" },
  failed: { label: "Failed", icon: AlertCircle, tone: "destructive" },
  error: { label: "Could not run", icon: AlertCircle, tone: "destructive" },
  pending: { label: "Pending", icon: Clock, tone: undefined },
} satisfies Record<CheckStatus, { label: string; icon: typeof Check; tone: StatusTone | undefined }>;

const resultGroups: { value: ResultGroup; label: string; icon: typeof Check }[] = [
  { value: "attention", label: "Needs attention", icon: AlertTriangle },
  { value: "pending", label: "Pending", icon: Clock },
  { value: "passed", label: "Passed", icon: Check },
];
const resultFilters = [{ value: "all", label: "All checks", icon: ListChecks }, ...resultGroups] as const;

function groupOf(status: CheckStatus): ResultGroup {
  return status === "passed" || status === "pending" ? status : "attention";
}

function statusLabel(status: CheckStatus, busy: boolean) {
  return status === "pending" && !busy ? "Not run" : statusInfo[status].label;
}

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

export default function StackChecks({ stack, ...tagProps }: TagPanelProps & { stack: Stack }) {
  const tags = useTagBrowser("checks", tagProps, stack.id);
  const { refreshKey, perform } = useActions();
  const jobs = useContext(JobsContext);
  const latest = jobs[0];
  const [progress, setProgress] = useState(0);
  const report = useAsync(() => api.checkReport(stack.id), `${refreshKey}/${latest?.id}/${latest?.status}/${progress}`);
  const action = useInlineJob();
  const job = report.data?.job;
  const activeJobId = action.running ? action.jobId : job?.id;
  const busy = action.running || job?.status === "running";
  const [showOutput, setShowOutput] = useState(false);
  const [filter, setFilter] = useState<ResultFilter>("all");
  const [query, setQuery] = useState("");
  const sideBySide = useMediaQuery(widePanelQuery);

  useEffect(() => {
    if (!activeJobId || !busy) return;
    return onEvent("job:output", ({ data }) => {
      if (data.id === activeJobId) setProgress((count) => count + 1);
    });
  }, [activeJobId, busy]);

  const definitions = stack.checks ?? [];
  const findings = new Map(report.data?.findings.map((finding) => [finding.id, finding]));
  const results = definitions.map<CheckResult>((definition) => {
    const finding = findings.get(definition.id);
    return { definition, finding, status: finding?.status || "pending" };
  });
  const counts = { all: results.length, attention: 0, passed: 0, pending: 0 };
  for (const result of results) counts[groupOf(result.status)]++;
  const needle = query.trim().toLowerCase();
  const visible = results.filter(({ definition, status }) =>
    tags.matches(definition.id) &&
    (filter === "all" || groupOf(status) === filter) &&
    [definition.name, definition.id, statusLabel(status, busy), ...tags.searchTerms(definition.id)].some((text) => text.toLowerCase().includes(needle)),
  );
  const groups = resultGroups.map((group) => ({
    ...group,
    results: visible.filter((result) => groupOf(result.status) === group.value),
  }));
  const { select } = tags;
  const { rows: tagRows, selectedRow: selectedTagRow, selected, groupControls } = tags.browse(
    results, visible, ({ definition }) => definition.id, groups.find((group) => group.results.length > 0)?.results[0],
  );
  const error = action.error ?? report.error ?? (job?.status === "failed" ? job.error : null);
  const progressText = () => {
    if (job?.status !== "running" || job.id !== activeJobId) return "Starting…";
    if (report.data?.repairing) return `Fixing and rechecking · ${report.data.repairing}`;
    return `Running · ${results.length - counts.pending} of ${results.length} checks complete`;
  };
  const lastActivity = job && new Date(job.status === "running" ? job.startedAt : job.endedAt);

  const run = () => void action.run(() => api.runChecks(stack.id));
  const details = selected && (
    <CheckDetails
      result={selected}
      key={selected.definition.id}
      tagEditor={can("SettingsService.EditTags") && (
        <ItemTags name={selected.definition.name} label="Check tags" {...tags.editorProps(selected.definition.id, selectedTagRow?.path)} />
      )}
      busy={busy}
      onFix={job && can("StackService.FixCheck") ? (fixId) => {
        select(selected.definition.id, selectedTagRow?.path);
        void action.run(() => api.fixCheck(stack.id, selected.definition.id, job.id, fixId));
      } : undefined}
    />
  );

  const renderResult = (result: CheckResult, isSelected: boolean, path?: string | null, depth?: number) => (
    <button
      type="button"
      className="check-result service-list-item"
      data-status={result.status}
      style={depth !== undefined ? tagIndent(depth) : undefined}
      aria-pressed={isSelected}
      onClick={() => { select(result.definition.id, path); }}
    >
      <span className="grid min-w-0 flex-1 gap-1 font-semibold [overflow-wrap:anywhere]">
        {result.definition.name}
        <TagBadges tags={tags.tagsFor(result.definition.id)} />
      </span>
      <CheckStatusBadge status={result.status} busy={busy} />
      <ChevronRight className="service-list-arrow" size={15} aria-hidden="true" />
    </button>
  );

  return (
    <div className="checks-workspace">
      <Surface render={<section />} className="checks-overview" aria-labelledby="checks-heading">
        <header className="checks-overview-header">
          <div className="flex min-w-0 items-center gap-3">
            <span className="checks-mark" aria-hidden="true"><ClipboardCheck size={24} /></span>
            <div className="min-w-0">
              <h1 id="checks-heading" className="page-title">Checks</h1>
              <p className="break-words text-sm text-muted-foreground">{stack.name}</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {can("StackService.EditChecks") && <CheckSettings stack={stack} disabled={busy} />}
            {busy && can("JobService.Cancel") && (
              <Button variant="outline" disabled={!activeJobId} onClick={() => activeJobId && void perform(api.cancelJob(activeJobId))}>
                <Square aria-hidden="true" />Cancel job
              </Button>
            )}
            {!busy && can("StackService.RunChecks") && (
              <Button disabled={definitions.length === 0} onClick={run}>
                <Play aria-hidden="true" />Run checks
              </Button>
            )}
          </div>
        </header>
        {definitions.length > 0 && (
          <div className="checks-overview-body">
            <div className="checks-metrics" role="group" aria-label="Filter checks by status">
              {resultFilters.map(({ value, label, icon: Icon }) => (
                <button
                  key={value}
                  type="button"
                  className="check-metric"
                  data-group={value}
                  aria-pressed={filter === value}
                  onClick={() => { setFilter(value); tags.resetGroups(); }}
                >
                  <Icon size={17} aria-hidden="true" />
                  <strong>{counts[value]}</strong>
                  <span>{label}</span>
                </button>
              ))}
            </div>
            <div className="checks-run-status [overflow-wrap:anywhere]">
              {busy ? (
                <InlineStatus text={progressText()} busy />
              ) : lastActivity && !Number.isNaN(lastActivity.valueOf()) ? (
                <p>{job?.status === "cancelled" ? "Cancelled" : "Last activity"} <time dateTime={lastActivity.toISOString()}>{dateTime.format(lastActivity)}</time></p>
              ) : (
                <p>{report.loading ? "Loading check results…" : "No run yet"}</p>
              )}
            </div>
          </div>
        )}
      </Surface>

      {error && <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>}

      {definitions.length === 0 ? (
        <Surface render={<section />} className="flex flex-col gap-1 px-4 py-5">
          <h2 className="font-bold">No checks configured</h2>
          <p className="text-sm text-muted-foreground">Add checks for tools, credentials, or local services.</p>
        </Surface>
      ) : (
        <Surface render={<section />} className="checks-results" aria-labelledby="check-results-heading">
          <div className="checks-results-toolbar">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 className="section-title" id="check-results-heading">Results</h2>
              <span className="text-sm text-muted-foreground">{visible.length} of {results.length}</span>
            </div>
            <div className="browser-toolbar-controls">
              <label className="service-search">
                <span className="sr-only">Search checks</span>
                <Search size={16} aria-hidden="true" />
                <Input type="search" placeholder="Find a check" value={query} onChange={(event) => { setQuery(event.target.value); tags.resetGroups(); }} />
              </label>
              {tags.availableTags.length > 0 && <TagFilters availableTags={tags.availableTags} selectedTags={tags.activeTags} onTagsChange={tags.filterTags} />}
            </div>
          </div>
          {visible.length === 0 ? (
            <p className="px-4 py-5 text-sm text-muted-foreground">
              {needle ? "No checks match your search." : "No checks match this status."}
            </p>
          ) : (
            <div className="checks-results-body">
              <div className="checks-list">
                {tagRows ? (
                  <TaggedList rows={tagRows} selected={selectedTagRow} groupControls={groupControls} inlineDetails={!sideBySide && details}
                    renderItem={(row, isSelected) => renderResult(row.item.value, isSelected, row.path, row.depth)} />
                ) : groups.filter((group) => group.results.length > 0).map((group) => (
                  <section key={group.value} aria-label={group.label}>
                    <h3 className="checks-list-heading">{group.label}</h3>
                    <ul>
                      {group.results.map((result) => {
                        const id = result.definition.id;
                        const isSelected = selected?.definition.id === id;
                        return (
                          <li key={id}>
                            {renderResult(result, isSelected)}
                            {!sideBySide && isSelected && details}
                          </li>
                        );
                      })}
                    </ul>
                  </section>
                ))}
              </div>
              {sideBySide && details}
            </div>
          )}
        </Surface>
      )}

      {activeJobId && (
        <CheckOutput jobId={activeJobId} title={job?.id === activeJobId ? job.title : undefined}
          busy={busy} open={showOutput} onOpenChange={setShowOutput} />
      )}
    </div>
  );
}

function CheckStatusBadge({ status, busy }: { status: CheckStatus; busy: boolean }) {
  const { icon: Icon, tone } = statusInfo[status];
  return (
    <StatusBadge tone={tone}>
      <Icon aria-hidden="true" />
      {statusLabel(status, busy)}
    </StatusBadge>
  );
}

function CheckDetails({ result, busy, onFix, tagEditor }: {
  tagEditor: React.ReactNode;
  result: CheckResult;
  busy: boolean;
  onFix?: (fixId: string) => void;
}) {
  const { definition, finding, status } = result;
  const titleId = useId();
  const hint = finding?.hint || (status !== "passed" ? definition.hint : undefined);
  const fixes = finding?.fixes ?? [];
  return (
    <section className="check-details" aria-labelledby={titleId} data-status={status}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <h3 id={titleId}>{definition.name}</h3>
        <CheckStatusBadge status={status} busy={busy} />
      </div>
      {hint && (
        <div className="grid gap-1">
          <h4 className="section-label">{status === "error" ? "Execution error" : "Guidance"}</h4>
          <p className="whitespace-pre-wrap text-sm text-muted-foreground [overflow-wrap:anywhere]">{hint}</p>
        </div>
      )}
      <div className="grid gap-1">
        <h4 className="section-label">Check command</h4>
        <pre className="check-command">{definition.run}</pre>
      </div>
      {tagEditor}
      {onFix && fixes.length > 0 && (
        <div className="grid gap-2">
          <h4 className="section-label">{fixes.length === 1 ? "Suggested fix" : "Fix options"}</h4>
          <ul className="grid gap-2">
            {fixes.map((fix) => {
              const command = definition.fixes?.find(({ id }) => id === fix.id)?.run;
              return (
                <li className="check-fix" key={fix.id}>
                  {command && <pre className="check-command">{command}</pre>}
                  <ConfirmButton
                    label={fix.label}
                    title={`${fix.label}?`}
                    description={command ?? ""}
                    confirmLabel="Apply and recheck"
                    disabled={busy || !command}
                    onConfirm={() => onFix(fix.id)}
                  />
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </section>
  );
}

function CheckOutput({ jobId, title, busy, open, onOpenChange }: {
  jobId: string;
  title?: string;
  busy: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const output = useJobOutput(open ? jobId : undefined, busy);
  return (
    <Collapsible className={cn(surfaceClassName, "check-output")} open={open} onOpenChange={onOpenChange}>
      <CollapsibleTrigger className="check-output-trigger group">
        <Terminal aria-hidden="true" size={17} />
        <span>Job output</span>
        <span className="min-w-0 flex-1 truncate text-xs font-normal text-muted-foreground" title={title}>{title}</span>
        {busy && <span className="text-xs font-normal text-muted-foreground">Live</span>}
        <ChevronDown className="-rotate-90 transition-transform duration-150 group-data-[panel-open]:rotate-0 motion-reduce:transition-none" size={16} aria-hidden="true" />
      </CollapsibleTrigger>
      <CollapsibleContent className="px-3 pb-3">
        <pre className="job-console check-output-console" aria-label="Check job output" tabIndex={0}>
          {output.length > 0 ? output.join("\n") : busy ? "Waiting for output…" : "No output."}
        </pre>
      </CollapsibleContent>
    </Collapsible>
  );
}
