// Shared five-level business alert severity contract for the web console.
// Keep this mapping aligned with internal/pkg/notify/severity.go:
//   info < warning < important < critical < disaster
// Only reviewed legacy aliases error/high map to important. "none" is a
// control signal and is deliberately not part of the business ladder.

export const ALERT_SEVERITY_ORDER = [
  'info',
  'warning',
  'important',
  'critical',
  'disaster',
] as const;

// Display order for filters/forms matches existing high-to-low UI order.
export const ALERT_SEVERITY_FILTER_ORDER = [
  'disaster',
  'critical',
  'important',
  'warning',
  'info',
] as const;

export type AlertSeverity = (typeof ALERT_SEVERITY_ORDER)[number];
// Wire values remain open strings so historical/unknown data renders safely.
export type AlertSeverityValue = string;

export type SeverityTone = 'danger' | 'warning' | 'info' | 'default';
export type SeverityIcon = 'siren' | 'alert' | 'info';

export type SeverityVisual = {
  tone: SeverityTone;
  badgeClass: string;
  dotClass: string;
  color: string;
  icon: SeverityIcon;
};

const LEGACY_ALIASES: Record<string, AlertSeverity> = {
  error: 'important',
  high: 'important',
};

const LABELS: Record<AlertSeverity, { zh: string; en: string }> = {
  info: { zh: '信息', en: 'Info' },
  warning: { zh: '一般', en: 'Warning' },
  important: { zh: '重要', en: 'Important' },
  critical: { zh: '严重', en: 'Critical' },
  disaster: { zh: '灾难', en: 'Disaster' },
};

const VISUALS: Record<AlertSeverity, SeverityVisual> = {
  disaster: {
    tone: 'danger',
    badgeClass: 'bg-red-500/25 text-red-100 ring-red-400/60',
    dotClass: 'bg-red-600',
    color: '#b91c1c',
    icon: 'siren',
  },
  critical: {
    tone: 'danger',
    badgeClass: 'bg-red-500/15 text-red-300 ring-red-500/40',
    dotClass: 'bg-red-500',
    color: '#ef4444',
    icon: 'siren',
  },
  important: {
    tone: 'warning',
    badgeClass: 'bg-orange-500/15 text-orange-300 ring-orange-500/40',
    dotClass: 'bg-orange-500',
    color: '#f97316',
    icon: 'alert',
  },
  warning: {
    tone: 'warning',
    badgeClass: 'bg-amber-500/10 text-amber-300 ring-amber-500/30',
    dotClass: 'bg-amber-500',
    color: '#f59e0b',
    icon: 'alert',
  },
  info: {
    tone: 'info',
    badgeClass: 'bg-sky-500/10 text-sky-300 ring-sky-500/30',
    dotClass: 'bg-sky-500',
    color: '#38bdf8',
    icon: 'info',
  },
};

const UNKNOWN_VISUAL: SeverityVisual = {
  tone: 'default',
  badgeClass: 'bg-zinc-800 text-zinc-300 ring-zinc-700',
  dotClass: 'bg-zinc-600',
  color: '#71717a',
  icon: 'alert',
};

export type SeverityTr = (zh: string, en: string) => string;

/** Normalize a wire value to a canonical five-level severity or null. */
export function normalizeSeverity(raw?: string | null): AlertSeverity | null {
  if (raw == null) return null;
  const s = raw.trim().toLowerCase();
  if (!s) return null;
  if (s in LEGACY_ALIASES) return LEGACY_ALIASES[s];
  if ((ALERT_SEVERITY_ORDER as readonly string[]).includes(s)) {
    return s as AlertSeverity;
  }
  return null;
}

/** 0-based ascending rank; aliases resolve to their canonical rank. */
export function severityRank(raw?: string | null): number | null {
  const canonical = normalizeSeverity(raw);
  if (!canonical) return null;
  return ALERT_SEVERITY_ORDER.indexOf(canonical);
}

/**
 * Mirrors backend notify.SeverityAtLeast: empty/unknown floor does not gate;
 * unknown or control-only actual never meets an explicit known floor.
 */
export function severityAtLeast(actual?: string | null, floor?: string | null): boolean {
  if (floor == null || floor.trim() === '') return true;
  const floorRank = severityRank(floor);
  if (floorRank == null) return true;
  const actualRank = severityRank(actual);
  if (actualRank == null) return false;
  return actualRank >= floorRank;
}

export function isKnownBusinessSeverity(raw?: string | null): boolean {
  return normalizeSeverity(raw) != null;
}

export function severityLabel(raw: string | null | undefined, tr: SeverityTr): string {
  const canonical = normalizeSeverity(raw);
  if (canonical) {
    const l = LABELS[canonical];
    return tr(l.zh, l.en);
  }
  if (raw && raw.trim() === 'none') {
    return tr('控制信号', 'Control signal');
  }
  if (raw && raw.trim()) return raw.trim();
  return tr('未知', 'Unknown');
}

export function severityOptions(tr: SeverityTr): { value: AlertSeverity; label: string }[] {
  return ALERT_SEVERITY_FILTER_ORDER.map((value) => ({
    value,
    label: severityLabel(value, tr),
  }));
}

export function severityVisual(raw?: string | null): SeverityVisual {
  const canonical = normalizeSeverity(raw);
  return canonical ? VISUALS[canonical] : UNKNOWN_VISUAL;
}

/** Chip tone for raw/external badge displays; unknown stays neutral (undefined). */
export function severityTone(raw?: string | null): 'danger' | 'warning' | 'info' | undefined {
  const tone = severityVisual(raw).tone;
  return tone === 'default' ? undefined : tone;
}

export function severityBadgeClass(raw?: string | null): string {
  return severityVisual(raw).badgeClass;
}

export function severityDotClass(raw?: string | null): string {
  return severityVisual(raw).dotClass;
}

export function severityColor(raw?: string | null): string {
  return severityVisual(raw).color;
}

/**
 * Return the original raw value of the highest known severity in values.
 * Unknown values never outrank known ones; if nothing is known, preserve the
 * first raw value (or empty string) so the caller can render it neutrally.
 */
export function highestSeverity(values: readonly string[]): string {
  let bestRaw = '';
  let bestRank = -1;
  for (const value of values) {
    const rank = severityRank(value);
    if (rank != null && rank > bestRank) {
      bestRank = rank;
      bestRaw = value;
    }
  }
  if (bestRank >= 0) return bestRaw;
  return values[0] ?? '';
}
