// Derive selectable alert field paths from a pasted Alertmanager webhook
// sample. Pure helper so the editor can offer path suggestions without a
// round trip.
function walk(value: unknown, prefix: string, out: Set<string>, depth: number): void {
  if (depth > 6) return;
  if (Array.isArray(value)) {
    if (value.length === 0) return;
    // Object arrays have no stable binding path; primitive arrays can be
    // referenced by their own path when the binding type allows it.
    if (value.some((item) => item !== null && typeof item === 'object')) return;
    if (prefix) out.add(prefix);
    return;
  }
  if (value !== null && typeof value === 'object') {
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      if (!key || key.includes('.')) continue;
      const next = prefix ? `${prefix}.${key}` : key;
      walk(child, next, out, depth + 1);
    }
    return;
  }
  if (prefix) out.add(prefix);
}

export function extractAlertPaths(payloadText: string): string[] {
  if (!payloadText.trim()) return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(payloadText);
  } catch {
    return [];
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return [];
  const obj = parsed as Record<string, unknown>;
  const alerts = Array.isArray(obj.alerts) ? obj.alerts : [obj];
  const out = new Set<string>();
  for (const alert of alerts) {
    if (alert !== null && typeof alert === 'object' && !Array.isArray(alert)) {
      walk(alert, '', out, 0);
    }
  }
  return Array.from(out).sort();
}
