import { useState } from "react";
import { Select, useRunning } from "@stack-orchestrator/ui-sdk";
import { Button } from "/sdk/bandstand/button.js";
import { Input } from "/sdk/bandstand/input.js";
import { defaults, levels, ranges, stamp } from "./views.js";

export default function Filters({ search, jump, children }) {
  const { query, data, latest, filter } = search;
  const running = useRunning(query.stack);
  const services = [...new Set([...query.services, ...(running?.services ?? []).map((s) => s.service),
    ...(data?.entries ?? []).map((r) => r.service).filter(Boolean)])].sort();
  const sources = running?.services.filter((s) => query.services.includes(s.service)).flatMap((s) => s.repos ?? []) ?? [];
  const range = ranges.find(([seconds]) => seconds === query.seconds);

  return <>
    <SearchFields key={JSON.stringify([query.container, query.field, query.value])} search={search} />
    <div className="log-tools log-selectors">
      <label><span>Service</span><Select value="" onChange={(v) => filter({ services: v ? [...query.services, v] : [] })}>
        <option value="">{query.services.length ? "Add service…" : "All services"}</option>
        {services.filter((s) => !query.services.includes(s)).map((s) => <option key={s} value={s}>{s}</option>)}
      </Select></label>
      <label><span>Severity</span><Select value={query.level} onChange={(level) => filter({ level })}>
        <option value="">All levels</option>
        {levels.map((v) => <option key={v} value={v}>{v}</option>)}
      </Select></label>
      <label><span>Time range</span><Select value={!query.end && range ? String(range[0]) : ""} onChange={(v) => filter({ end: undefined, seconds: Number(v) })}>
        {(query.end || !range) && <option value="" disabled>Selection</option>}
        {ranges.map(([s, label]) => <option value={s} key={s}>{label}</option>)}
      </Select></label>
      {latest.length > 0 && <label><span>Jump to event</span><Select value="" onChange={(id) => {
        const item = latest[Number(id)];
        if (id && item) jump(item);
      }}>
        <option value="">Recent activity…</option>
        {latest.slice(0, 50).map((e, i) => <option key={i} value={i}>{stamp.format(new Date(e.time))} · {e.marker} · {e.message}</option>)}
      </Select></label>}
      {children}
    </div>
    {query.services.length > 0 && <div className="log-tools">
      {query.services.map((s) => <Button size="sm" key={s} variant="secondary" aria-label={"Remove " + s}
        onClick={() => filter({ services: query.services.filter((v) => v !== s) })}>{s} ×</Button>)}
      {!!sources.length && <span className="log-muted">Running now · {sources.map((r) => [r.repo, r.branch, r.commit].filter(Boolean).join(" ")).join(" · ")}</span>}
    </div>}
  </>;
}

function SearchFields({ search }) {
  const { query, draft, setDraft, data, apply } = search;
  const [more, setMore] = useState(Boolean(query.container || query.field || query.value));
  const input = (name) => ({
    value: draft[name],
    onChange: (e) => setDraft({ ...draft, [name]: e.target.value }),
  });
  const containers = [...new Set((data?.entries ?? []).map((r) => r.container).filter(Boolean))];
  return (
    <form onSubmit={(event) => { event.preventDefault(); apply(draft); }}>
      <div className="log-tools">
        <Input type="search" {...input("text")} aria-label="Search messages" maxLength={512} placeholder="Search messages across services" />
        <Button variant="outline" type="button" aria-expanded={more} onClick={() => setMore(!more)}>Filters</Button>
        <Button type="submit">Search</Button>
        <Button className="log-reset" type="button" size="sm" variant="ghost" onClick={() => apply(defaults(query.stack))}>Reset</Button>
      </div>
      <div hidden={!more}>
        <div className="log-tools log-extra">
          <Input list="log-containers" aria-label="Container" maxLength={128} placeholder="Container name" {...input("container")} />
          <datalist id="log-containers">{containers.map((name) => <option key={name} value={name} />)}</datalist>
          <Input aria-label="JSON field" placeholder="JSON field" {...input("field")} maxLength={128} />
          <Input aria-label="Field value" placeholder="Exact value" {...input("value")} maxLength={512} />
        </div>
      </div>
    </form>
  );
}
