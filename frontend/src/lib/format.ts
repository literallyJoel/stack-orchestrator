export function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function basename(path: string): string {
  return path.split("/").filter(Boolean).pop() ?? path;
}

export function dirname(path: string): string {
  const parts = path.split("/").filter(Boolean);
  return "/" + parts.slice(0, -1).join("/");
}

const relative = new Intl.RelativeTimeFormat("en-GB", { numeric: "auto" });

export function timeAgo(unixSeconds: number): string {
  const seconds = Math.round(unixSeconds - Date.now() / 1000);
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ["year", 31536000],
    ["month", 2592000],
    ["week", 604800],
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
  ];
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) return relative.format(Math.round(seconds / size), unit);
  }
  return "just now";
}
export function overlayElementId(id: string): string {
  return `overlay-${id}`;
}
