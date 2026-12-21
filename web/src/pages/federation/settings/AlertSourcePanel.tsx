import { useMemo, useState } from 'react';
import { Check, Plus, Search } from 'lucide-react';

import { Button, Input, Label, Textarea } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import {
  formatSampleValue,
  parseAlertSample,
  SAMPLE_ALERT_PAYLOAD,
  type AlertFieldGroup,
  type AlertFieldOption,
} from './alertPaths';

const GROUPS: { key: AlertFieldGroup; zh: string; en: string }[] = [
  { key: 'labels', zh: 'labels', en: 'labels' },
  { key: 'annotations', zh: 'annotations', en: 'annotations' },
  { key: 'system', zh: '系统字段', en: 'System fields' },
  { key: 'other', zh: '其他', en: 'Other' },
];

export function AlertSourcePanel({
  payloadText,
  onPayloadChange,
  fieldOptions,
  usedPaths,
  onPickField,
}: {
  payloadText: string;
  onPayloadChange(value: string): void;
  fieldOptions: AlertFieldOption[];
  usedPaths: Set<string>;
  onPickField(path: string): void;
}) {
  const { tr } = useI18n();
  const [search, setSearch] = useState('');

  const sample = useMemo(() => parseAlertSample(payloadText), [payloadText]);
  const hasInput = payloadText.trim() !== '';
  const invalid = hasInput && sample === null;

  const filtered = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) return fieldOptions;
    return fieldOptions.filter((option) => {
      if (option.path.toLowerCase().includes(query)) return true;
      return option.hasSample && formatSampleValue(option.sampleValue, 200).toLowerCase().includes(query);
    });
  }, [fieldOptions, search]);

  return (
    <section className="flex min-w-0 flex-col gap-2 rounded-md border border-zinc-800 bg-zinc-900/30 p-3">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
          {tr('告警数据源', 'Alert data source')}
        </h4>
        <Button
          variant="outline"
          size="sm"
          type="button"
          onClick={() => onPayloadChange(SAMPLE_ALERT_PAYLOAD)}
        >
          {tr('填入示例载荷', 'Load sample')}
        </Button>
      </div>

      <div>
        <Label htmlFor="ab-source-payload">{tr('Alertmanager 载荷 JSON', 'Alertmanager payload JSON')}</Label>
        <Textarea
          id="ab-source-payload"
          rows={6}
          value={payloadText}
          onChange={(e) => onPayloadChange(e.target.value)}
          placeholder={SAMPLE_ALERT_PAYLOAD}
          className="mt-1 font-mono text-[11px]"
        />
        <p
          className={`mt-1 text-[11px] ${
            invalid ? 'text-amber-300' : 'text-text-faint'
          }`}
        >
          {invalid
            ? tr('样例载荷不是合法 JSON 对象', 'Sample payload is not a valid JSON object')
            : sample
              ? tr(
                  `样例已解析：${sample.alerts.length} 条告警`,
                  `Sample parsed: ${sample.alerts.length} alert(s)`,
                )
              : tr('粘贴样例后可看到字段示例值', 'Paste a sample to see field values')}
        </p>
      </div>

      <div className="relative">
        <Search
          size={13}
          className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-text-faint"
          aria-hidden="true"
        />
        <Input
          aria-label={tr('搜索告警字段', 'Search alert fields')}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={tr('搜索字段路径或示例值', 'Search path or sample value')}
          className="pl-7 text-xs"
        />
      </div>

      <p className="text-[11px] text-text-faint">
        {tr('点击字段添加到右侧映射：', 'Click a field to add it to the mapping on the right:')}
      </p>

      <div className="max-h-[28rem] space-y-2 overflow-y-auto pr-1">
        {filtered.length === 0 ? (
          <p className="py-4 text-center text-[11px] text-text-faint">
            {tr('没有匹配的告警字段', 'No matching alert fields')}
          </p>
        ) : (
          GROUPS.map((group) => {
            const options = filtered.filter((option) => option.group === group.key);
            if (options.length === 0) return null;
            return (
              <div key={group.key} className="space-y-0.5">
                <div className="px-1 text-[10px] font-semibold uppercase tracking-wide text-text-faint">
                  {tr(group.zh, group.en)} ({options.length})
                </div>
                {options.map((option) => {
                  const used = usedPaths.has(option.path);
                  const label = option.path === '.' ? tr('整条告警 (.)', 'Whole alert (.)') : option.path;
                  return (
                    <button
                      key={option.path}
                      type="button"
                      onClick={() => onPickField(option.path)}
                      aria-label={tr(`使用告警字段 ${option.path}`, `Use alert field ${option.path}`)}
                      className="group flex w-full flex-col rounded px-2 py-1.5 text-left hover:bg-zinc-800/70 focus:outline-none focus-visible:ring-1 focus-visible:ring-zinc-500"
                    >
                      <span className="flex w-full items-center gap-1.5">
                        <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-text">
                          {label}
                        </span>
                        {used && (
                          <Check
                            size={12}
                            className="shrink-0 text-emerald-400"
                            aria-label={tr('已用于映射', 'Used in mapping')}
                          />
                        )}
                        <Plus
                          size={12}
                          className="shrink-0 text-text-faint opacity-0 transition-opacity group-hover:opacity-100"
                          aria-hidden="true"
                        />
                      </span>
                      {option.hasSample && (
                        <span className="mt-0.5 block w-full truncate text-[10px] text-text-faint">
                          {tr('示例：', 'Sample: ')}
                          {formatSampleValue(option.sampleValue, 64)}
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            );
          })
        )}
      </div>
    </section>
  );
}
