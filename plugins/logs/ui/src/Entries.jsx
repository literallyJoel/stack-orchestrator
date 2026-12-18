import { useLayoutEffect, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { Button } from "/sdk/bandstand/button.js";
import { bucketIndex } from "./timeline.js";
import { around, clock, stamp } from "./views.js";

const rowHeight = 32;

export default function Entries({ rows, history, live, pause, filter, data, selected }) {
  const viewport = useRef(null);
  const selectedLine = useRef(null);
  const revealSelection = useRef(false);
  const detail = useRef(null);
  const [expanded, setExpanded] = useState(null);
  const chosen = rows.includes(expanded) ? expanded : null;
  const active = selected && data.buckets?.length ? bucketIndex(data, selected.time) : -1;
  const index = selected ? rows.indexOf(selected) : -1;
  const list = useVirtualizer({
    count: rows.length,
    getScrollElement: () => viewport.current,
    estimateSize: () => rowHeight,
    initialRect: { width: 800, height: 360 },
    overscan: 8,
  });

  useLayoutEffect(() => {
    if (live && viewport.current) {
      setExpanded(null);
      viewport.current.scrollTop = viewport.current.scrollHeight;
    }
  }, [live, rows]);

  useLayoutEffect(() => {
    const el = viewport.current;
    revealSelection.current = index >= 0;
    if (el && index >= 0) {
      setExpanded(null);
      const rowsAbove = Math.floor(el.clientHeight / (2 * rowHeight));
      el.scrollTop = Math.max(0, index - rowsAbove) * rowHeight;
    }
  }, [index, selected?.time]);

  // The virtual list may mount the selected line one render after scrolling.
  // Reveal it once, then let the reader scroll freely.
  useLayoutEffect(() => {
    if (!revealSelection.current || !selectedLine.current) return;
    revealSelection.current = false;
    selectedLine.current.scrollIntoView?.({ block: "nearest" });
  });

  useLayoutEffect(() => {
    if (chosen) detail.current?.scrollIntoView?.({ block: "nearest" });
  }, [chosen]);

  if (!rows.length) return <p className="log-empty">No matches. Try a longer range or remove a filter.</p>;
  return (
    <div className="log-results">
      <div className="log-scroll" role="region" aria-label="Log entries" ref={viewport} style={{ "--row-height": rowHeight + "px" }}
        onScroll={({ currentTarget: el }) => {
          if (live && el.scrollHeight - el.scrollTop - el.clientHeight > rowHeight) pause();
        }}>
        <div style={{ height: list.getTotalSize(), position: "relative" }}>
          {list.getVirtualItems().map((item) => {
            const row = rows[item.index];
            return <button key={item.key} className="log-line" data-level={row.level}
              ref={row === selected ? selectedLine : null}
              data-overlap={active >= 0 && bucketIndex(data, row.time) === active || undefined}
              aria-current={row === selected || undefined}
              data-context={!!row.marker || undefined} aria-expanded={chosen === row}
              style={{ transform: `translateY(${item.start}px)` }}
              onClick={() => { pause(); setExpanded(chosen === row ? null : row); }}>
              <time dateTime={row.time} title={new Date(row.time).toLocaleString()}>{clock.format(new Date(row.time))}</time>
              <span className="log-origin" title={row.source}>{row.marker || row.service || row.source || "—"}</span>
              <span className="log-level">{row.level}</span>
              <span>{row.message}</span>
            </button>;
          })}
        </div>
      </div>
      {chosen && <section ref={detail} aria-label="Entry details" className="log-details">
        <header className="log-tools">
          <strong>{[chosen.source, chosen.service].filter(Boolean).join(" / ")}</strong>
          <time>{new Date(chosen.time).toLocaleString()}</time>
          {chosen.container && <button onClick={() => filter({ container: chosen.container })}>{chosen.container}</button>}
          <Button size="sm" className="log-right" variant="outline" onClick={() => filter(around(chosen.time))}>Around this time</Button>
          <Button size="icon-sm" variant="ghost" aria-label="Close details" onClick={() => setExpanded(null)}>×</Button>
        </header>
        <pre>{chosen.message}</pre>
        {!chosen.marker && <RevisionContext row={chosen} history={history} />}
        {Object.entries(chosen.fields ?? {}).map(([key, value]) => (
          <div key={key} className="log-field">
            <strong>{key}</strong>
            <code>{value}</code>
            {!chosen.marker && key !== "stream" && value && value.length <= 512 && /^[\w][\w.-]{0,127}$/.test(key) &&
              <Button variant="outline" size="sm" onClick={() => filter({ field: key, value })}>Filter</Button>}
          </div>
        ))}
      </section>}
    </div>
  );
}

// These are snapshots from the last known change, not an assertion about
// which checkout a particular container was built from.
function RevisionContext({ row, history }) {
  const before = history.filter((e) => Date.parse(e.time) <= Date.parse(row.time) && (!e.service || e.service === row.service));
  const overlay = before.find((e) => e.fields?.event?.startsWith("overlay."));
  const revision = before.find((e) => Object.keys(e.fields ?? {}).some((key) => key.startsWith("commit.")));
  return [overlay, revision].filter(Boolean).map((e) => (
    <div key={e.time + e.source} className="log-muted">
      {stamp.format(new Date(e.time))} · {e.message}
      {Object.entries(e.fields).filter(([k]) => /^(branch|commit)\./.test(k)).map(([key, value]) => (
        <code key={key}> · {key.slice(7)} {value}</code>
      ))}
    </div>
  ));
}
