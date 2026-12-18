// How plugin UIs write numbers, sizes and times.

const units = ["B", "KB", "MB", "GB", "TB"];

export function formatBytes(bytes) {
  const i = bytes > 0 ? Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1) : 0;
  return `${(bytes / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export const percent = (value) => `${Math.round(value)}%`;

/** A time as milliseconds: an ISO string, or Unix seconds as the history uses. */
export function toMs(time) {
  if (typeof time === "number") return time * 1000;
  const ms = Date.parse(time);
  return Number.isNaN(ms) ? undefined : ms;
}

/** A span of milliseconds in its two largest units: "45s", "12m", "3h 20m", "2d 4h". */
export function duration(ms) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return minutes % 60 ? `${hours}h ${minutes % 60}m` : `${hours}h`;
  const days = Math.floor(hours / 24);
  return hours % 24 ? `${days}d ${hours % 24}h` : `${days}d`;
}

/** How long ago a time was: "just now", "5 min ago", "3 h ago", "2 d ago". */
export function ago(time, now = Date.now()) {
  const ms = toMs(time);
  if (ms === undefined) return "";
  const seconds = Math.max(0, Math.round((now - ms) / 1000));
  if (seconds < 45) return "just now";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  return `${Math.round(hours / 24)} d ago`;
}

/** A time of day, with the date when it is not today. */
export function clock(time, now = Date.now()) {
  const ms = toMs(time);
  if (ms === undefined) return "";
  const date = new Date(ms);
  const hm = date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return new Date(now).toDateString() === date.toDateString()
    ? hm
    : `${date.toLocaleDateString([], { day: "numeric", month: "short" })}, ${hm}`;
}

/** Whole days from now until a time, negative once it has passed. */
export function daysUntil(time, now = Date.now()) {
  const ms = toMs(time);
  return ms === undefined ? undefined : Math.floor((ms - now) / 86_400_000);
}

export const plural = (count, one, many = `${one}s`) => `${count} ${count === 1 ? one : many}`;
