export const levels = ["trace", "debug", "info", "warn", "error", "fatal"];
export const ranges = [
  [300, "5 min"], [900, "15 min"], [3600, "1 hour"], [21600, "6 hours"], [86400, "24 hours"], [604800, "7 days"],
];

export function defaults(stack, service) {
  return { stack, services: service ? [service] : [], text: "", level: "", container: "", field: "", value: "", seconds: 900 };
}

// A view is data only. Rebuild the allowed fields when reading the clipboard
// or local storage, and always use the recipient's selected stack.
export function encodeView(query) {
  const { stack, services, ...fields } = query;
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(fields)) if (value) params.set(key, value);
  for (const service of services) params.append("service", service);
  return "logs:v1?" + params;
}

export function decodeView(text, stack) {
  if (!text.startsWith("logs:v1?") || text.length > 8192) throw new Error("Paste a view copied from Logs.");
  const params = new URLSearchParams(text.slice(8));
  const q = defaults(stack);
  for (const key of ["text", "level", "container", "field", "value"]) q[key] = params.get(key) ?? "";
  q.services = params.getAll("service");
  q.seconds = Number(params.get("seconds"));
  if (!Number.isInteger(q.seconds) || q.seconds < 1 || q.seconds > 604800 || q.services.length > 32 ||
    Boolean(q.field) !== Boolean(q.value) || (q.level && !levels.includes(q.level))) {
    throw new Error("This view has invalid filters.");
  }
  if (params.has("end")) {
    const end = Date.parse(params.get("end"));
    if (!Number.isFinite(end)) throw new Error("This view has an invalid end time.");
    q.end = new Date(end).toISOString();
  }
  return q;
}

export function around(time) {
  return { seconds: 300, end: new Date(Date.parse(time) + 60_000).toISOString() };
}

export function counts(buckets) {
  return buckets.reduce((sum, b) => ({ total: sum.total + b.count, errors: sum.errors + b.errors }), { total: 0, errors: 0 });
}

export const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
export const stamp = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
