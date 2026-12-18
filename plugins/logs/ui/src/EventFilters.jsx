import { useState } from "react";
import { Button } from "/sdk/bandstand/button.js";
import { readPreference, savePreference } from "./preferences.js";

export function useEventFilters(stack) {
  const key = "hidden:" + stack;
  const [hidden, setHidden] = useState(() => {
    const saved = readPreference(key);
    return new Set(Array.isArray(saved) ? saved : []);
  });
  const [compact, setCompact] = useState(() => readPreference("compact") === true);
  const [context, setContext] = useState(true);
  const [error, setError] = useState(false);

  function change(next) {
    setHidden(next);
    setContext(true);
    setError(!savePreference(key, [...next]));
  }

  function display(next) {
    setCompact(next);
    setError(!savePreference("compact", next));
  }

  return { context, setContext, hidden, change, compact, display, error };
}

export default function EventFilters({ types, filters }) {
  const [open, setOpen] = useState(false);
  const { hidden, change, error, context } = filters;
  const visible = context ? types.filter((type) => !hidden.has(type.id)).length : 0;
  function toggle(id) {
    const next = new Set(hidden);
    if (hidden.has(id)) next.delete(id);
    else next.add(id);
    change(next);
  }

  return <>
    <Button size="sm" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>
      Events{types.length > 0 && ` · ${visible}/${types.length}`}
    </Button>
    {open && <section className="log-events" aria-label="Event types">
      <div className="log-tools">
        <strong>Chart</strong>
        <label><input type="radio" name="event-display" checked={!filters.compact} onChange={() => filters.display(false)} /> Labelled rows</label>
        <label><input type="radio" name="event-display" checked={filters.compact} onChange={() => filters.display(true)} /> Compact</label>
        <div className="log-tools log-right">
          <Button variant="ghost" size="sm" onClick={() => change(new Set())}>Show all</Button>
          <Button variant="ghost" size="sm" onClick={() => change(new Set(types.map((type) => type.id)))}>Hide all</Button>
        </div>
      </div>
      <div className="log-type-options">
        {types.map(({ id, marker, source }) => (
          <label key={id}>
            <input type="checkbox" checked={!hidden.has(id)} onChange={() => toggle(id)} />
            {marker} <span className="log-muted">{source}</span>
          </label>
        ))}
      </div>
      <p className="log-muted">{error ? "Couldn’t save these choices on this device." : "Chart style applies to all stacks on this device. Event filters apply to this stack."}</p>
    </section>}
  </>;
}
