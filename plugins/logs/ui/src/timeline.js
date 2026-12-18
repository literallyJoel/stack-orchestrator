// The host already names activity kinds. Plugin sources supply their own
// display labels in the same marker field.
const activityLabels = {
  "overlay.switched": "Overlay switch",
  "overlay.temporary.started": "Temporary overlay",
  "overlay.temporary.ended": "Temporary overlay",
  "container.restarted": "Restart",
  "container.oom": "Out of memory",
  "container.exited": "Container exit",
  "container.healthy": "Health check",
  "container.unhealthy": "Health check",
};

function activityRow(item) {
  const branches = Object.entries(item.branches ?? {}).map(([repo, branch]) => ["branch." + repo, branch]);
  return {
    marker: activityLabels[item.kind] ?? item.kind.replaceAll(".", " "),
    source: item.kind.split(".")[0], time: item.time,
    level: item.severity === "warning" ? "warn" : item.severity, message: item.message, service: item.service,
    fields: {
      event: item.kind, ...Object.fromEntries(branches),
      ...item.overlay && { overlay: item.overlay }, ...item.job && { job: item.job },
    },
  };
}

export function eventKey(event) {
  return JSON.stringify([event.time, event.source, event.marker, event.service, event.message]);
}

export function typeKey(event) {
  return JSON.stringify([event.source, event.marker]);
}

export function timeline({ activity, recent, data }, query, context, hidden) {
  const entries = data?.entries ?? [];
  const start = Date.parse(data?.start);
  const end = Date.parse(data?.end);
  const events = activity.map(activityRow);
  const inRange = events.filter((event) => {
    const at = Date.parse(event.time);
    return at >= start && at <= end &&
      (!event.service || !query.services.length || query.services.includes(event.service));
  });
  // A shared historical view may predate the recent event picker.
  const history = new Map();
  const types = new Map();
  for (const event of [...events, ...(recent ?? []), ...entries.filter((row) => row.marker)]) {
    const id = typeKey(event);
    types.set(id, { id, marker: event.marker, source: event.source });
    history.set(eventKey(event), event);
  }
  const visible = (event) => context && !hidden.has(typeKey(event));
  const latest = [...history.values()].filter(visible).sort((a, b) => Date.parse(b.time) - Date.parse(a.time));
  const rows = [...entries, ...inRange].filter((row) => !row.marker || visible(row))
    .sort((a, b) => Date.parse(a.time) - Date.parse(b.time));
  const markers = rows.filter((row) => row.marker);
  return { rows, markers, latest, types: [...types.values()].sort((a, b) => a.marker.localeCompare(b.marker)) };
}

// VictoriaLogs rounds the first bucket down to the start of its interval.
// Keep the bars, markers and highlighted lines on that same time scale.
export function bucketPosition({ buckets, step }, time) {
  const elapsed = Date.parse(time) - Date.parse(buckets[0].time);
  return Math.min(buckets.length, Math.max(0, elapsed / (step * 1000)));
}

export function bucketIndex(data, time) {
  return Math.min(data.buckets.length - 1, Math.floor(bucketPosition(data, time)));
}

export function bucketRange({ start, end, step, buckets }, a, b = a) {
  const from = Math.max(Date.parse(start), Date.parse(buckets[Math.min(a, b)].time));
  const to = Math.min(Date.parse(end), Date.parse(buckets[Math.max(a, b)].time) + step * 1000);
  return { from, to };
}
