// Pure helpers for deriving selectable alert fields and sample values from a
// pasted Alertmanager webhook payload. Keep this file UI-agnostic.

export type AlertFieldGroup = 'labels' | 'annotations' | 'system' | 'other';

export type AlertFieldOption = {
  path: string;
  group: AlertFieldGroup;
  hasSample: boolean;
  sampleValue?: unknown;
};

export const SAMPLE_ALERT_PAYLOAD = JSON.stringify(
  {
    receiver: 'yida-cgzair',
    status: 'firing',
    alerts: [
      {
        status: 'firing',
        labels: { alertname: 'HighCPU', severity: 'critical', host: 'node-1' },
        annotations: { title: 'CPU usage high', summary: 'CPU > 90%', details: '...' },
        startsAt: '2026-12-21T08:00:00Z',
        endsAt: '0001-01-01T00:00:00Z',
        fingerprint: 'abc123',
      },
    ],
  },
  null,
  2,
);

// Alert fields that exist on every alert object even without a sample payload.
export const SYSTEM_ALERT_PATHS = ['status', 'fingerprint', 'startsAt', 'endsAt', '.'] as const;

// Common paths offered before a sample payload is pasted. Sample extraction
// replaces/augments these once a payload is available.
export const COMMON_ALERT_PATHS = [
  'labels.alertname',
  'labels.severity',
  'annotations.title',
  'annotations.summary',
  'annotations.description',
] as const;

const GROUP_ORDER: AlertFieldGroup[] = ['labels', 'annotations', 'system', 'other'];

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

export type ParsedAlertEntry = {
  index: number;
  alert: Record<string, unknown>;
};

export type ParsedAlertSample = {
  payload: Record<string, unknown>;
  alerts: Record<string, unknown>[];
  entries: ParsedAlertEntry[];
};

export function parseAlertSample(payloadText: string): ParsedAlertSample | null {
  if (!payloadText.trim()) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(payloadText);
  } catch {
    return null;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  const payload = parsed as Record<string, unknown>;
  const rawAlerts = Array.isArray(payload.alerts) ? payload.alerts : [payload];
  const alerts: Record<string, unknown>[] = [];
  const entries: ParsedAlertEntry[] = [];
  rawAlerts.forEach((item, index) => {
    if (item !== null && typeof item === 'object' && !Array.isArray(item)) {
      const alert = item as Record<string, unknown>;
      alerts.push(alert);
      entries.push({ index, alert });
    }
  });
  return { payload, alerts, entries };
}

// Return a payload containing only the selected alert indices. Invalid or
// non-array payloads are returned unchanged so existing validation shows the
// original error.
export function filterAlertPayload(payloadText: string, selectedIndices: number[]): string {
  if (!payloadText.trim()) return payloadText;
  let parsed: unknown;
  try {
    parsed = JSON.parse(payloadText);
  } catch {
    return payloadText;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return payloadText;
  const payload = parsed as Record<string, unknown>;
  if (!Array.isArray(payload.alerts)) return payloadText;
  const selected = new Set(selectedIndices);
  const alerts = (payload.alerts as unknown[]).filter((_, index) => selected.has(index));
  if (alerts.length === payload.alerts.length) return payloadText;
  return JSON.stringify({ ...payload, alerts }, null, 2);
}

function collectSampleEntries(
  value: unknown,
  prefix: string,
  out: Map<string, unknown>,
  depth: number,
): void {
  if (depth > 6) return;
  if (Array.isArray(value)) {
    if (value.length === 0) return;
    if (value.some((item) => item !== null && typeof item === 'object')) return;
    if (prefix && !out.has(prefix)) out.set(prefix, value);
    return;
  }
  if (value !== null && typeof value === 'object') {
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      if (!key || key.includes('.')) continue;
      const next = prefix ? `${prefix}.${key}` : key;
      collectSampleEntries(child, next, out, depth + 1);
    }
    return;
  }
  if (prefix && !out.has(prefix)) out.set(prefix, value);
}

function resolveInObject(root: Record<string, unknown>, path: string): { found: boolean; value?: unknown } {
  if (!path) return { found: false };
  if (path === '.') return { found: true, value: root };
  let current: unknown = root;
  for (const segment of path.split('.')) {
    if (current !== null && typeof current === 'object' && !Array.isArray(current)) {
      if (!Object.prototype.hasOwnProperty.call(current, segment)) return { found: false };
      current = (current as Record<string, unknown>)[segment];
    } else if (Array.isArray(current) && /^\d+$/.test(segment)) {
      const index = Number(segment);
      if (index >= current.length) return { found: false };
      current = current[index];
    } else {
      return { found: false };
    }
    if (current === undefined) return { found: false };
  }
  return { found: true, value: current };
}

export function resolveSamplePath(
  payloadText: string,
  path: string,
): { validPayload: boolean; found: boolean; value?: unknown } {
  const sample = parseAlertSample(payloadText);
  if (!sample) return { validPayload: false, found: false };
  const alert = sample.alerts[0];
  if (!alert) return { validPayload: true, found: false };
  const resolved = resolveInObject(alert, path);
  return { validPayload: true, found: resolved.found, value: resolved.value };
}

export function alertFieldGroup(path: string): AlertFieldGroup {
  if (path === '.' || (SYSTEM_ALERT_PATHS as readonly string[]).includes(path)) return 'system';
  if (path.startsWith('labels.')) return 'labels';
  if (path.startsWith('annotations.')) return 'annotations';
  return 'other';
}

export function buildAlertFieldOptions(payloadText: string): AlertFieldOption[] {
  const sample = parseAlertSample(payloadText);
  const sampleValues = new Map<string, unknown>();
  if (sample) {
    for (const alert of sample.alerts) {
      collectSampleEntries(alert, '', sampleValues, 0);
    }
    if (sample.alerts.length > 0 && !sampleValues.has('.')) {
      sampleValues.set('.', sample.alerts[0]);
    }
  }

  const paths = new Set<string>([...COMMON_ALERT_PATHS, ...SYSTEM_ALERT_PATHS]);
  for (const path of sampleValues.keys()) paths.add(path);

  const options = Array.from(paths).map((path) => {
    const hasSample = sampleValues.has(path);
    const option: AlertFieldOption = { path, group: alertFieldGroup(path), hasSample };
    if (hasSample) option.sampleValue = sampleValues.get(path);
    return option;
  });

  return options.sort((a, b) => {
    const groupDiff = GROUP_ORDER.indexOf(a.group) - GROUP_ORDER.indexOf(b.group);
    if (groupDiff !== 0) return groupDiff;
    if (a.group === 'system') {
      const aIndex = (SYSTEM_ALERT_PATHS as readonly string[]).indexOf(a.path);
      const bIndex = (SYSTEM_ALERT_PATHS as readonly string[]).indexOf(b.path);
      if (aIndex !== bIndex) return aIndex - bIndex;
    }
    return a.path.localeCompare(b.path);
  });
}

export function formatSampleValue(value: unknown, maxLength = 80): string {
  let text: string;
  if (value === null) {
    text = 'null';
  } else if (typeof value === 'string') {
    text = value;
  } else if (typeof value === 'number' || typeof value === 'boolean') {
    text = String(value);
  } else {
    try {
      text = JSON.stringify(value) ?? String(value);
    } catch {
      text = String(value);
    }
  }
  if (text.length > maxLength) return `${text.slice(0, Math.max(0, maxLength - 1))}…`;
  return text;
}
