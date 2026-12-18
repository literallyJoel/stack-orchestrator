// A plugin can be absent on one server and return on another. Preserve its
// position while inserting new keys after their default predecessor.
function mergeOrder(defaults: string[], saved: string[]): string[] {
  const merged = [...saved];
  defaults.forEach((key, i) => {
    if (merged.includes(key)) return;
    const position = i === 0 ? 0 : merged.indexOf(defaults[i - 1]) + 1;
    merged.splice(position, 0, key);
  });
  return merged;
}

export function applyOrder(defaults: string[], saved: string[]): string[] {
  return mergeOrder(defaults, saved).filter((key) => defaults.includes(key));
}

export function moved(keys: string[], key: string, to: number): string[] {
  const from = keys.indexOf(key);
  if (from < 0) return keys;
  const next = [...keys];
  next.splice(from, 1);
  next.splice(Math.max(0, Math.min(keys.length - 1, to)), 0, key);
  return next;
}

export function moveKey(defaults: string[], saved: string[], key: string, index: number): string[] {
  const slots = mergeOrder(defaults, saved);
  const visible = slots.filter((k) => defaults.includes(k));
  const next = moved(visible, key, index);
  if (next === visible) return saved;
  let n = 0;
  return slots.map((k) => defaults.includes(k) ? next[n++] : k);
}
