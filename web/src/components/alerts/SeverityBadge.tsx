import { AlertTriangle, Info, Siren } from 'lucide-react';

import { useI18n } from '@/i18n/locale';
import { normalizeSeverity, severityLabel, severityVisual } from '@/lib/alertSeverity';
import { cn } from '@/lib/cn';

type Props = {
  severity: string | null | undefined;
  className?: string;
};

/**
 * Shared five-level severity badge for native alerts, rule tables and
 * incident detail. The visible text is localized; the raw wire value stays
 * in title/aria-label/data attributes for troubleshooting and aliases.
 */
export function SeverityBadge({ severity, className }: Props) {
  const { tr } = useI18n();
  const raw = (severity ?? '').trim();
  const canonical = normalizeSeverity(raw);
  const visual = severityVisual(raw);
  const label = severityLabel(raw, tr);
  const Icon = visual.icon === 'siren' ? Siren : visual.icon === 'info' ? Info : AlertTriangle;
  const title = canonical
    ? raw.toLowerCase() === canonical
      ? `severity: ${raw}`
      : `severity: ${raw} → ${canonical}`
    : `severity: ${raw || 'unknown'}`;

  return (
    <span
      data-severity={raw}
      data-canonical-severity={canonical ?? ''}
      data-tone={visual.tone}
      title={title}
      aria-label={`${tr('级别', 'Severity')}: ${label} (${raw || 'unknown'})`}
      className={cn(
        'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium ring-1 ring-inset',
        visual.badgeClass,
        className,
      )}
    >
      <Icon size={11} aria-hidden="true" />
      {label}
    </span>
  );
}
