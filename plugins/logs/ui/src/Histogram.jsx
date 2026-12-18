import { useRef, useState } from "react";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import EventTracks, { describeEvent } from "./EventTracks.jsx";
import { bucketIndex, bucketRange } from "./timeline.js";
import { counts, stamp } from "./views.js";

export default function Histogram({ data, markers = [], compact, selected, inspect, zoom }) {
  const { buckets, start, end } = data;
  const plot = useRef(null);
  const [drag, setDrag] = useState(null);
  const [focus, setFocus] = useState(0);
  if (!buckets?.length) return null;
  const peak = Math.max(1, ...buckets.map((b) => b.count));
  const totals = counts(buckets);
  const position = (e) => {
    const box = e.currentTarget.getBoundingClientRect();
    return Math.max(0, Math.min(buckets.length - 1, Math.floor((e.clientX - box.left) / box.width * buckets.length)));
  };
  const select = (a, b) => {
    const { from, to } = bucketRange(data, a, b);
    zoom({ end: new Date(to).toISOString(), seconds: Math.max(1, Math.ceil((to - from) / 1000)) });
  };
  const showRows = markers.length > 0 && !compact;
  const byBucket = Map.groupBy(markers, (event) => bucketIndex(data, event.time));
  const active = selected ? bucketIndex(data, selected.time) : -1;
  return (
    <div className="log-chart">
      <div className="log-tools"><strong>{plural(totals.total, "container line")}</strong>
        <span className={totals.errors ? "log-error" : "log-muted"}>{plural(totals.errors, "error")}{totals.total > 0 && ` · ${(100 * totals.errors / totals.total).toFixed(1)}%`}</span>
        {zoom && <span className="log-muted log-right">Select or drag to zoom</span>}
      </div>
      <div className="log-plot" data-events={showRows || undefined} data-compact={compact && markers.length > 0 || undefined}>
        {showRows && <span className="log-track-label">Log volume</span>}
        <div ref={plot} className="log-bars" role="group" aria-label="Log volume"
          onPointerDown={zoom && ((e) => {
            if (e.button !== 0) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            const start = position(e);
            setDrag([start, start]);
          })}
          onPointerMove={(e) => { if (drag) setDrag([drag[0], position(e)]); }}
          onPointerCancel={() => setDrag(null)}
          onPointerUp={(e) => { if (drag) select(drag[0], position(e)); setDrag(null); }}>
          {buckets.map(({ time, count, errors }, i) => {
            const events = byBucket.get(i) ?? [];
            const title = [`${new Date(time).toLocaleString()} · ${plural(count, "line")} · ${plural(errors, "error")}`, ...events.map(describeEvent)].join("\n");
            const Bar = zoom ? "button" : "div";
            return <Bar key={time} title={title} aria-label={title}
              tabIndex={zoom ? (i === Math.min(focus, buckets.length - 1) ? 0 : -1) : undefined}
              onKeyDown={zoom && ((e) => {
                if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
                e.preventDefault();
                const next = Math.max(0, Math.min(buckets.length - 1, i + (e.key === "ArrowLeft" ? -1 : 1)));
                setFocus(next);
                e.currentTarget.parentElement.children[next].focus();
              })}
              data-selected={drag && i >= Math.min(...drag) && i <= Math.max(...drag) || undefined}
              data-active={i === active || undefined}
              onClick={zoom && ((e) => { if (e.detail === 0) select(i, i); })}>
              <span style={{ height: (count / peak * 100) + "%" }}><i style={{ height: (errors / (count || 1) * 100) + "%" }} /></span>
            </Bar>;
          })}
        </div>
        {markers.length > 0 && <EventTracks data={data} markers={markers} compact={compact} plot={plot}
          selected={selected} inspect={inspect} zoom={(i) => select(i, i)} />}
        {start && <div className="log-tools log-muted log-axis"><span>{stamp.format(new Date(start))}</span><span className="log-right">{stamp.format(new Date(end))}</span></div>}
      </div>
    </div>
  );
}
