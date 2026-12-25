import { useState } from 'react';

import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

// 模型定义和模型描述 — the model's own documentation.
//
// The definition is one sentence (256 code points at most); the description can
// be several paragraphs, so long descriptions are clamped until expanded. The
// model detail page uses the wide layout; compact is for narrow surfaces such as
// the service tree's model node card.
const DESCRIPTION_PREVIEW_CHARS = 160;
const DESCRIPTION_PREVIEW_LINES = 3;

export function ModelDocumentation({
  definition,
  description,
  className,
  compact = false,
}: {
  definition?: string;
  description?: string;
  className?: string;
  compact?: boolean;
}) {
  const { tr } = useI18n();
  const [expanded, setExpanded] = useState(false);
  if (!definition && !description) return null;

  const longDescription = Boolean(
    description &&
      (Array.from(description).length > DESCRIPTION_PREVIEW_CHARS ||
        description.split('\n').length > DESCRIPTION_PREVIEW_LINES),
  );
  const clamped = longDescription && !expanded;
  const rowClass = compact
    ? 'min-w-0'
    : 'flex min-w-0 flex-col gap-0.5 sm:flex-row sm:gap-3';
  const labelClass = compact
    ? 'text-[10px] font-medium text-text-faint'
    : 'shrink-0 text-[11px] font-medium text-text-muted sm:w-32';
  const textClass = 'min-w-0 whitespace-pre-wrap text-text [overflow-wrap:anywhere]';

  return (
    <div className={className}>
      <dl className={cn('min-w-0 text-xs leading-5', compact ? 'space-y-1.5' : 'space-y-2')}>
        {definition && (
          <div className={rowClass}>
            <dt className={labelClass}>{tr('模型定义', 'Model definition')}</dt>
            <dd className={cn(textClass, !compact && 'flex-1')}>{definition}</dd>
          </div>
        )}
        {description && (
          <div className={rowClass}>
            <dt className={labelClass}>{tr('模型描述', 'Model description')}</dt>
            <dd className={cn('min-w-0', !compact && 'flex-1')}>
              <p className={cn(textClass, clamped && 'line-clamp-3')}>{description}</p>
              {longDescription && (
                <Button
                  variant="plain"
                  size="sm"
                  type="button"
                  aria-expanded={expanded}
                  onClick={() => setExpanded((current) => !current)}
                  className="cmdb-liquid-plain-action mt-1 inline-flex h-auto items-center px-0 py-0 text-[11px] font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-500"
                >
                  {expanded ? tr('收起描述', 'Show less') : tr('展开描述', 'Show full description')}
                </Button>
              )}
            </dd>
          </div>
        )}
      </dl>
    </div>
  );
}
