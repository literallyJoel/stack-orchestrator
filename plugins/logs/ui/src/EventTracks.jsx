import { useLayoutEffect, useState } from "react";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import { Button } from "/sdk/bandstand/button.js";
import { clock } from "./views.js";
import { bucketIndex, bucketPosition, bucketRange, eventKey, typeKey } from "./timeline.js";

// Keep adjacent buttons reachable, even when several events occupy one
// pixel. Each cluster retains its individual events in chronological order.
function clusters(events, data, width, selected) {
  const position = (item) => bucketPosition(data, item.time) / data.buckets.length * width;
  const groups = [];
  for (const event of events) {
    const x = position(event);
    const last = groups.at(-1);
    if (last && x - last.x < 28) {
      last.items.push(event);
      if (event === selected) last.x = x;
    } else {
      groups.push({ x, items: [event] });
    }
  }
  // Labels yield to other markers. The pin itself never moves to fit text.
  let rightEdge = 0;
  for (const [i, group] of groups.entries()) {
    const next = groups[i + 1]?.x ?? width + 14;
    if (next - group.x >= 96) {
      group.side = "right";
      rightEdge = group.x + 80;
    } else {
      if (group.x - rightEdge >= 80) group.side = "left";
      rightEdge = group.x + 14;
    }
  }
  return groups;
}

export default function EventTracks({ data, markers, compact, selected, inspect, zoom, plot }) {
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(plot.current);
    return () => observer.disconnect();
  }, [plot]);

  const tracks = Map.groupBy(markers, compact ? () => "all" : typeKey);
  const lanes = [...tracks].map(([id, events]) => ({
    id, name: events[0].marker, source: events[0].source, groups: clusters(events, data, width, selected),
  }));
  const active = selected && lanes.flatMap((lane) => lane.groups).find((group) => group.items.includes(selected));

  return <>
    {lanes.map(({ id, name, source, groups }) => (
      <div className="log-track" key={id}>
        {!compact && <span className="log-track-label" title={source}>
          {name}{lanes.some((lane) => lane.name === name && lane.id !== id) && <small> · {source}</small>}
        </span>}
        <div className="log-track-line">
          {groups.map(({ x, items, side }) => {
            const pressed = items === active?.items;
            const anchor = pressed ? selected : items[0];
            const summary = items.map(describeEvent).join("\n");
            return <button key={eventKey(items[0])} style={{ left: x }} title={summary}
              aria-label={summary} aria-pressed={pressed} onClick={() => inspect(pressed ? null : anchor)}>
              <span>{items.length > 1 ? items.length : null}</span>
              {side && <time aria-hidden="true" data-side={side}>
                {clock.format(new Date(anchor.time))}
              </time>}
            </button>;
          })}
        </div>
      </div>
    ))}
    {active && <EventDetails data={data} items={active.items} selected={selected} inspect={inspect} zoom={zoom} />}
  </>;
}

export function describeEvent(item) {
  return item.marker + " · " + clock.format(new Date(item.time)) + " · " + item.message;
}

function EventDetails({ data, items, selected, inspect, zoom }) {
  const index = bucketIndex(data, selected.time);
  const bucket = data.buckets[index];
  const { from, to } = bucketRange(data, index);
  return <section className="log-event-detail" aria-label="Selected event">
    <header className="log-tools">
      <strong>{selected.marker}</strong>
      <span className="log-muted">{selected.source}</span>
      <span>{clock.format(from)}–{clock.format(to)} · {plural(bucket.count, "container line")} · {plural(bucket.errors, "error")}</span>
      <Button className="log-right" size="sm" variant="outline" onClick={() => zoom(index)}>Zoom to interval</Button>
      <Button size="icon-sm" variant="ghost" aria-label="Close event" onClick={() => inspect(null)}>×</Button>
    </header>
    <div className="log-event-list">
      {items.map((item) => <button key={eventKey(item)} aria-pressed={item === selected} onClick={() => inspect(item)}>
        <time>{clock.format(new Date(item.time))}</time>
        <span>{item.marker} · {item.message}</span>
      </button>)}
    </div>
  </section>;
}
