import { memo, useId, useMemo, useState } from "react";
import { useActivity, useStatsHistory } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { LineChart, colours, markerStyles, niceMax, summarise } from "./charts.jsx";
import { formatBytes, percent, plural } from "@stack-orchestrator/plugin-ui/format.js";
import { Empty, Loaded } from "./parts.jsx";

const windows = [
  { seconds: 3600, short: "1h", name: "hour" },
  { seconds: 6 * 3600, short: "6h", name: "6 hours" },
  { seconds: 24 * 3600, short: "24h", name: "24 hours" },
];

const markerKinds = {
  "deploy.finished": "deploy",
  "rollback.finished": "rollback",
  "container.restarted": "restart",
  "container.oom": "restart",
};

/** The deploys, rollbacks and restarts of the activity feed that belong on a timeline of this stack. */
export function markersOf(items, stackId) {
  return (items ?? []).flatMap((item) => {
    const kind = markerKinds[item.kind];
    const time = Date.parse(item.time) / 1000;
    if (!kind || Number.isNaN(time) || (item.stack && stackId && item.stack !== stackId)) return [];
    if (item.status && item.status !== "succeeded") return [];
    return [{ id: item.id, kind, time, message: item.message, service: item.service }];
  });
}

function WindowPicker({ value, onChange }) {
  return (
    <div role="group" aria-label="Time window" className="flex gap-1">
      {windows.map((w) => (
        <Button key={w.seconds} size="sm" variant={w.seconds === value ? "secondary" : "outline"} aria-pressed={w.seconds === value}
          aria-label={`Last ${w.name}`} onClick={() => onChange(w.seconds)}>
          {w.short}
        </Button>
      ))}
    </div>
  );
}

function Legend({ markers }) {
  const kinds = Object.keys(markerStyles).filter((kind) => markers.some((m) => m.kind === kind));
  if (kinds.length === 0) return null;
  return (
    <ul aria-label="Marks on the graphs" className="m-0 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-muted-foreground">
      {kinds.map((kind) => {
        const style = markerStyles[kind];
        const count = markers.filter((m) => m.kind === kind).length;
        return (
          <li key={kind} className="flex items-center gap-1.5">
            <svg width="18" height="10" aria-hidden="true">
              <line x1="1" x2="17" y1="5" y2="5" stroke={style.colour} strokeWidth="2" strokeDasharray={style.dash} />
            </svg>
            {style.name}{count > 1 ? ` ×${count}` : ""}
          </li>
        );
      })}
    </ul>
  );
}

/** Host CPU, memory and disk, and each container's CPU and memory, over a window, with the deploys, rollbacks and restarts on them. */
export const HistoryCard = memo(function HistoryCard({ stackId }) {
  const [seconds, setSeconds] = useState(3600);
  const [expanded, setExpanded] = useState(false);
  const charts = useId();
  const [service, setService] = useState("");
  const history = useStatsHistory(seconds, stackId);
  const activity = useActivity(200);
  const pick = useId();
  const marks = useMemo(() => markersOf(activity, history?.stackId), [activity, history?.stackId]);
  const named = windows.find((w) => w.seconds === seconds);
  const start = history ? (history.times.at(-1) ?? 0) - seconds : 0;
  const inRange = marks.filter((m) => m.time >= start);

  const containers = (history?.containers ?? []).filter((c) => summarise(c.cpuPercent) || summarise(c.memoryBytes));
  const services = Map.groupBy(containers, (c) => c.service);
  const chosen = services.has(service) ? service : "";
  const shown = services.get(chosen) ?? containers;
  const roomy = shown.length === 1;
  const controls = (
    <div className="flex flex-wrap items-center gap-2">
      {containers.length > 0 && (
        <Button className="dashboard-chart-toggle" size="sm" variant="outline" aria-controls={charts}
          aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {expanded ? "Hide" : "Show"} container charts ({containers.length})
        </Button>
      )}
      <WindowPicker value={seconds} onChange={setSeconds} />
    </div>
  );

  return (
    <Loaded title="History" value={history} action={controls}>
      {history && history.times.length === 0 ? (
        <Empty>No samples yet. The server records one every 10 seconds, and they will appear here.</Empty>
      ) : history && (
        <>
          <div className="grid grid-cols-1 gap-3 @min-[38rem]:grid-cols-3">
            <LineChart title="Host CPU" times={history.times} values={history.host.cpuPercent} windowSeconds={seconds} intervalSeconds={history.intervalSeconds}
              yMax={100} colour={colours.cpu} format={percent} markers={inRange} showScale />
            <LineChart title="Host memory" times={history.times} values={history.host.memoryUsedBytes} windowSeconds={seconds} intervalSeconds={history.intervalSeconds}
              yMax={history.hostMemoryTotalBytes || niceMax(summarise(history.host.memoryUsedBytes)?.max ?? 1)}
              colour={colours.memory} format={formatBytes} markers={inRange} showScale />
            <LineChart title="Host disk" times={history.times} values={history.host.diskUsedBytes} windowSeconds={seconds} intervalSeconds={history.intervalSeconds}
              yMax={history.hostDiskTotalBytes || niceMax(summarise(history.host.diskUsedBytes)?.max ?? 1)}
              colour={colours.disk} format={formatBytes} markers={inRange} showScale />
          </div>

          <div id={charts} hidden={!history.stackId} data-collapsed={!expanded && containers.length > 0} className="dashboard-container-charts grid grid-cols-1 gap-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="m-0 text-xs font-semibold">Containers</h3>
              {services.size > 1 && (
                <label className="flex min-w-0 items-center gap-2 text-muted-foreground" htmlFor={pick}>
                  Show
                  <select id={pick} value={chosen} onChange={(event) => setService(event.target.value)}
                    className="min-w-0 rounded-md border border-outline bg-card px-2 py-1 text-foreground">
                    <option value="">All services</option>
                    {Array.from(services.keys(), (name) => <option key={name} value={name}>{name}</option>)}
                  </select>
                </label>
              )}
            </div>
            {shown.length === 0 ? (
              <Empty>No container measurements in the last {named.name}.</Empty>
            ) : (
              <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,28rem),1fr))] gap-3">
                {shown.map((c) => {
                  const label = services.get(c.service).length > 1 ? c.container : c.service;
                  const own = inRange.filter((m) => m.kind !== "restart" || m.service === c.service);
                  const cpuTop = niceMax(summarise(c.cpuPercent)?.max ?? 0, 10);
                  const memTop = (summarise(c.memoryBytes)?.max ?? 1) * 1.1;
                  const height = roomy ? 64 : 40;
                  return (
                    <section key={c.container} aria-label={label} className="@container grid min-w-0 grid-cols-1 gap-1 rounded-md border border-border p-2">
                      <h4 className="m-0 wrap-anywhere text-xs font-semibold">{label}</h4>
                      <div className="grid grid-cols-1 gap-3 @min-[24rem]:grid-cols-2">
                        <LineChart title={`${label} CPU`} caption="CPU" times={history.times} values={c.cpuPercent} windowSeconds={seconds} intervalSeconds={history.intervalSeconds}
                          yMax={cpuTop} colour={colours.cpu} format={percent} markers={own} height={height} showScale />
                        <LineChart title={`${label} memory`} caption="Memory" times={history.times} values={c.memoryBytes} windowSeconds={seconds} intervalSeconds={history.intervalSeconds}
                          yMax={memTop} colour={colours.memory} format={formatBytes} markers={own} height={height} />
                      </div>
                    </section>
                  );
                })}
              </div>
            )}
          </div>
          <Legend markers={inRange} />
          {inRange.length > 0 && (
            <p className="sr-only">
              In this window: {plural(inRange.filter((m) => m.kind === "deploy").length, "deploy")},{" "}
              {plural(inRange.filter((m) => m.kind === "rollback").length, "rollback")},{" "}
              {plural(inRange.filter((m) => m.kind === "restart").length, "restart")}.
            </p>
          )}
        </>
      )}
    </Loaded>
  );
});
