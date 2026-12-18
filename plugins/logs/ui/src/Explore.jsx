import { useState } from "react";
import { useStacksOverview, Select } from "@stack-orchestrator/ui-sdk";
import { plural } from "@stack-orchestrator/plugin-ui/format.js";
import { useLogSearch } from "./useLogSearch.js";
import { Card, CardContent } from "/sdk/bandstand/card.js";
import { Button } from "/sdk/bandstand/button.js";
import Filters from "./Filters.jsx";
import EventFilters, { useEventFilters } from "./EventFilters.jsx";
import { eventKey } from "./timeline.js";
import Entries from "./Entries.jsx";
import Histogram from "./Histogram.jsx";
import Views from "./Views.jsx";
import { around, defaults } from "./views.js";
import "./style.css";

export default function Explore({ params = {} }) {
  const stacks = useStacksOverview();
  if (!stacks) return <p>Loading stacks…</p>;
  if (!stacks.length) return <p>Add a stack to search its logs.</p>;
  const initial = stacks.find((s) => s.id === params.stack) ?? stacks.find((s) => s.active) ?? stacks[0];
  return <StackPicker key={JSON.stringify([initial.id, params.service])} initial={initial.id} stacks={stacks} service={params.service} />;
}

function StackPicker({ initial, stacks, service }) {
  const [selected, setSelected] = useState(initial);
  const stack = stacks.find((s) => s.id === selected) ?? stacks[0];
  return <Viewer key={stack.id} stack={stack} service={initial === stack.id ? service : undefined}
    picker={<Select aria-label="Stack" value={stack.id} onChange={setSelected}>
      {stacks.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
    </Select>} />;
}

function Viewer({ stack, service, picker }) {
  const [views, setViews] = useState(false);
  const filters = useEventFilters(stack.id);
  const [inspected, setInspected] = useState(null);
  const search = useLogSearch(stack.id, service, filters);
  const { query, data, error, loading, live, paused, rows, markers, latest, pause, resume, apply, filter, refresh } = search;

  const selected = inspected && markers.find((event) => eventKey(event) === inspected);

  function inspect(event) {
    if (event) pause();
    setInspected(event ? eventKey(event) : null);
  }

  function jump(item) {
    inspect(item);
    apply({ ...defaults(stack.id, item.service), ...around(item.time) });
  }

  return <div className="log-view">
    <header className="log-tools log-heading">
      <h1>Logs</h1>
      {picker}
      <div className="log-tools log-right">
        <Button variant="outline" size="sm" aria-expanded={views} onClick={() => setViews(!views)}>Views</Button>
        <Button size="sm" variant="outline" onClick={refresh} disabled={loading}>Refresh</Button>
        <Button size="sm" disabled={!data} aria-pressed={live} onClick={live ? pause : () => { inspect(null); resume(); }}>{live ? "Pause live" : paused ? "Resume live" : "Go live"}</Button>
      </div>
    </header>
    <Card size="sm"><CardContent className="log-controls">
      {views && <Views query={query} apply={apply} end={data?.end} />}
      <Filters search={search} jump={jump}>
        <EventFilters types={search.types} filters={filters} />
      </Filters>
      {data && <Histogram data={data} markers={markers} compact={filters.compact} selected={selected} inspect={inspect} zoom={filter} />}
    </CardContent></Card>
    <div className="log-tools">
      <span role="status" className="log-state" data-live={live || undefined}>
        {error ? "Disconnected" : live ? "Live · 3s" : paused ? "Paused" : loading ? "Searching…" : "Snapshot"}
      </span>
      {data && <span>{data.truncated ? "Latest " : ""}{plural(rows.length, "entry", "entries")}</span>}
      <label className="log-right"><input type="checkbox" checked={filters.context} onChange={(e) => filters.setContext(e.target.checked)} /> Show context</label>
    </div>
    {error && <p role="alert">{error} <Button size="sm" variant="outline" onClick={refresh}>Retry</Button></p>}
    {data?.truncated && <p className="log-muted">
      Showing the latest matches. {live ? "Busy services can skip lines between refreshes. " : ""}
      Narrow the time range or add a filter to see more.
    </p>}
    {data?.warnings?.map((warning) => <p key={warning} className="log-muted">{warning}</p>)}
    {data && <Entries key={JSON.stringify(query)} rows={rows} history={latest} data={data} selected={selected} live={live} pause={pause} filter={filter} />}
  </div>;
}
