export function providerLabel(p) {
  return p.ready ? p.name : `${p.name} (${p.note || "not ready"})`;
}
