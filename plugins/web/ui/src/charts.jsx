import { useState } from "react";
import { clock } from "@stack-orchestrator/plugin-ui/format.js";

// Plain SVG, no chart library. Colours come from the app's tokens and are mixed
// with the text colour, so a line keeps its contrast in both themes.
export const colours = {
  cpu: "color-mix(in srgb, var(--teal) 45%, var(--foreground))",
  memory: "color-mix(in srgb, var(--pink) 50%, var(--foreground))",
  disk: "color-mix(in srgb, var(--sun) 40%, var(--foreground))",
  up: "var(--positive)",
  down: "var(--destructive)",
};

/** What happens on a timeline, as a line: how it is drawn, so that colour is not its only difference. */
export const markerStyles = {
  deploy: { name: "Deploy", colour: "var(--positive)", dash: undefined },
  rollback: { name: "Rollback", colour: "var(--destructive)", dash: "5 3" },
  restart: { name: "Restart", colour: "color-mix(in srgb, var(--sun) 40%, var(--foreground))", dash: "1 3" },
};

/** The latest value of a series, and its lowest and highest, or null when it has none. */
export function summarise(values) {
  let last;
  let min;
  let max;
  for (const value of values) {
    if (value === null || value === undefined) continue;
    last = value;
    if (min === undefined || value < min) min = value;
    if (max === undefined || value > max) max = value;
  }
  return last === undefined ? null : { last, min, max };
}

/** The next round number (1, 2, 5, 10, 20, 50…) at or above `value`, and at least `floor`. */
export function niceMax(value, floor = 1) {
  const target = Math.max(value, floor);
  const power = 10 ** Math.floor(Math.log10(target));
  return [1, 2, 5, 10].map((step) => step * power).find((step) => step >= target) ?? target;
}

// Runs of consecutive points, so a gap (null) breaks the line instead of joining across it.
function runs(points, maxGap) {
  const out = [];
  let current = [];
  for (const point of points) {
    if (current.length && (!point || point.time - current.at(-1).time > maxGap)) {
      out.push(current);
      current = [];
    }
    if (point) current.push(point);
  }
  if (current.length) out.push(current);
  return out;
}

const W = 300;

/**
 * One series over time: a line with a faint area, in a box that is as wide as
 * its container. `times` are Unix seconds; the box ends at the last time and
 * starts `windowSeconds` earlier, so a short history sits at the right.
 * Hover shows the value under the pointer; the text under it is what a screen
 * reader gets.
 */
export function LineChart({ title, caption = title, times, values, windowSeconds, intervalSeconds, yMax, colour, format, markers = [], height = 64, showScale = false }) {
  const [hover, setHover] = useState(null);
  const summary = summarise(values);
  const end = times.at(-1) ?? 0;
  const start = windowSeconds ? end - windowSeconds : (times[0] ?? 0);
  const span = Math.max(end - start, 1);
  const top = yMax > 0 ? yMax : 1;
  const x = (time) => ((time - start) / span) * W;
  const y = (value) => height - (Math.min(Math.max(value, 0), top) / top) * height;
  const points = values.map((value, i) => (value == null ? null : { time: times[i], x: x(times[i]), y: y(value), i }));
  const reading = values.at(-1) == null ? "last seen" : "latest sample";
  const latest = summary ? `${reading} ${format(summary.last)}` : "";
  const label = summary
    ? `${title}: ${latest}, lowest ${format(summary.min)}, highest ${format(summary.max)}`
    : `${title}: no data yet`;

  const move = (event) => {
    const box = event.currentTarget.getBoundingClientRect();
    if (box.width === 0) return;
    const time = start + ((event.clientX - box.left) / box.width) * span;
    // A blank part of the window must not snap to a distant measurement.
    let best = -1;
    let distance = Math.max(intervalSeconds ?? 0, span / box.width);
    times.forEach((sample, i) => {
      const gap = Math.abs(sample - time);
      if (gap <= distance) {
        best = i;
        distance = gap;
      }
    });
    setHover(best);
  };
  const shown = hover !== null && values[hover] != null ? hover : null;

  return (
    <figure className="dashboard-chart m-0 grid min-w-0 grid-cols-1 content-start gap-1" style={{ "--chart-height": `${height / 16}rem` }}>
      <figcaption className="flex flex-wrap items-baseline justify-between gap-x-2">
        <span className="font-medium">{caption}</span>
        <span className="font-semibold tabular-nums" aria-hidden="true">
          {hover === null ? latest : shown === null ? "No sample" : `${clock(times[shown])} · ${format(values[shown])}`}
        </span>
      </figcaption>
      {summary ? (
        <div role="img" aria-label={label} data-chart className="relative touch-pan-y"
          onPointerMove={move} onPointerLeave={() => setHover(null)}>
          <svg viewBox={`0 0 ${W} ${height}`} preserveAspectRatio="none" aria-hidden="true"
            className="block h-(--chart-height) w-full overflow-visible rounded-sm bg-muted/40">
            {[0.5].map((fraction) => (
              <line key={fraction} x1="0" x2={W} y1={height * fraction} y2={height * fraction}
                stroke="var(--border)" strokeWidth="1" vectorEffect="non-scaling-stroke" opacity="0.6" />
            ))}
            {markers.filter((m) => m.time >= start && m.time <= end).map((m) => (
              <line key={`${m.kind}-${m.id}`} x1={x(m.time)} x2={x(m.time)} y1="0" y2={height}
                stroke={markerStyles[m.kind].colour} strokeWidth="1.5" strokeDasharray={markerStyles[m.kind].dash}
                vectorEffect="non-scaling-stroke">
                <title>{`${markerStyles[m.kind].name}: ${m.message}`}</title>
              </line>
            ))}
            {runs(points, intervalSeconds ? intervalSeconds * 2 : Infinity).map((run) => (
              <g key={run[0].i}>
                {run.length > 1 && (
                  <path d={`M${run[0].x} ${height} ${run.map((p) => `L${p.x} ${p.y}`).join(" ")} L${run.at(-1).x} ${height}Z`}
                    fill={colour} opacity="0.14" />
                )}
                <path d={run.length > 1 ? `M${run.map((p) => `${p.x} ${p.y}`).join(" L")}` : `M${run[0].x} ${run[0].y}h0.01`}
                  fill="none" stroke={colour} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"
                  vectorEffect="non-scaling-stroke" />
              </g>
            ))}
            {shown !== null && (
              <line x1={x(times[shown])} x2={x(times[shown])} y1="0" y2={height} stroke="var(--foreground)" strokeWidth="1"
                vectorEffect="non-scaling-stroke" />
            )}
          </svg>
          {showScale && (
            <span className="pointer-events-none absolute left-1 top-0.5 text-[0.65rem] tabular-nums text-muted-foreground">
              {format(top)}
            </span>
          )}
        </div>
      ) : (
        <div role="img" aria-label={label} className="grid h-(--chart-height) place-items-center rounded-sm bg-muted/40 text-muted-foreground">
          No data yet
        </div>
      )}
      {summary && (
        <p className="m-0 tabular-nums text-muted-foreground" data-summary>
          Min {format(summary.min)} · max {format(summary.max)}
        </p>
      )}
    </figure>
  );
}

/**
 * The last probes of an endpoint as a row of bars: a bar for each, as tall as
 * its latency (a failed one is full height, in the failure colour).
 */
export function ProbeBars({ recent }) {
  const slowest = Math.max(1, ...recent.filter((p) => p.up).map((p) => p.latencyMs));
  const up = recent.filter((p) => p.up).length;
  const label = recent.length === 0
    ? "No checks yet"
    : `Last ${recent.length} checks: ${up} up, ${recent.length - up} down`;
  const step = 5;
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${30 * step} 16`} className="h-4 w-full" preserveAspectRatio="none">
      {recent.map((probe, i) => {
        const h = probe.up ? 3 + (probe.latencyMs / slowest) * 11 : 16;
        return (
          <rect key={probe.time} x={(30 - recent.length + i) * step} y={16 - h} width={step - 1.5} height={h} rx="0.8"
            fill={probe.up ? colours.up : colours.down} opacity={probe.up ? 0.8 : 1}>
            <title>{probe.up ? `Up, ${probe.latencyMs} ms` : "Down"}</title>
          </rect>
        );
      })}
    </svg>
  );
}
