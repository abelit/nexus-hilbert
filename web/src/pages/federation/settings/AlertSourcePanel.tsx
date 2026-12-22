import { useEffect, useMemo, useState } from 'react';
import { Check, Plus, Search } from 'lucide-react';

import { Button, Checkbox, Input, Label, Select, Textarea } from '@/components/ui';
import type { AlertSampleSource } from '@/api/alertBindings';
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

function sourceKindLabel(kind: string): string {
  switch (kind) {
    case 'alertmanager':
      return 'Alertmanager';
    case 'latest_alert':
      return 'Morse';
    default:
      return 'Prometheus';
  }
}

function alertPrimaryText(alert: Record<string, unknown>, index: number): string {
  const labels =
    alert.labels && typeof alert.labels === 'object' && !Array.isArray(alert.labels)
      ? (alert.labels as Record<string, unknown>)
      : {};
  const annotations =
    alert.annotations && typeof alert.annotations === 'object' && !Array.isArray(alert.annotations)
      ? (alert.annotations as Record<string, unknown>)
      : {};
  for (const value of [annotations.title, labels.alert_name_cn, labels.alertname]) {
    if (typeof value === 'string' && value.trim()) return value.trim();
  }
  return `#${index + 1}`;
}

function alertSecondaryText(alert: Record<string, unknown>, index: number): string {
  const labels =
    alert.labels && typeof alert.labels === 'object' && !Array.isArray(alert.labels)
      ? (alert.labels as Record<string, unknown>)
      : {};
  const parts: string[] = [];
  if (typeof labels.alertname === 'string' && labels.alertname) parts.push(labels.alertname);
  if (typeof alert.status === 'string' && alert.status) parts.push(alert.status);
  if (typeof alert.fingerprint === 'string' && alert.fingerprint) parts.push(alert.fingerprint);
  if (typeof alert.startsAt === 'string' && alert.startsAt) parts.push(alert.startsAt);
  return parts.join(' · ') || `#${index + 1}`;
}

export function AlertSourcePanel({
  payloadText,
  onPayloadChange,
  fieldOptions,
  usedPaths,
  onPickField,
  sampleSources,
  sampleSourcesLoading,
  sampleSourcesError,
  fetchingSample,
  sampleFetchError,
  sampleFetchNotice,
  onFetchSample,
  selectedAlertIndices,
  onSelectedAlertsChange,
}: {
  payloadText: string;
  onPayloadChange(value: string): void;
  fieldOptions: AlertFieldOption[];
  usedPaths: Set<string>;
  onPickField(path: string): void;
  sampleSources: AlertSampleSource[];
  sampleSourcesLoading: boolean;
  sampleSourcesError: string | null;
  fetchingSample: boolean;
  sampleFetchError: string | null;
  sampleFetchNotice: string | null;
  onFetchSample(source: AlertSampleSource): void;
  selectedAlertIndices: number[];
  onSelectedAlertsChange(indices: number[]): void;
}) {
  const { tr } = useI18n();
  const [search, setSearch] = useState('');
  const [selectedSourceID, setSelectedSourceID] = useState('');

  useEffect(() => {
    if (sampleSources.length === 0) {
      if (selectedSourceID) setSelectedSourceID('');
      return;
    }
    if (!sampleSources.some((source) => source.id === selectedSourceID)) {
      setSelectedSourceID(sampleSources[0].id);
    }
  }, [sampleSources, selectedSourceID]);

  const selectedSource = sampleSources.find((source) => source.id === selectedSourceID) ?? sampleSources[0];
  const sourceOptions = sampleSources.map((source) => ({
    value: source.id,
    label: `${source.name} · ${sourceKindLabel(source.kind)}`,
    keywords: `${source.name} ${source.kind} ${source.id}`,
  }));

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

      {sampleSourcesLoading && (
        <p className="text-[11px] text-text-faint">
          {tr('正在读取已配置的告警来源…', 'Loading configured alert sources…')}
        </p>
      )}
      {!sampleSourcesLoading && sampleSourcesError && (
        <p className="break-words text-[11px] text-amber-300">
          {tr('实时告警来源加载失败：', 'Failed to load live alert sources: ')}
          {sampleSourcesError}
        </p>
      )}
      {!sampleSourcesLoading && !sampleSourcesError && sampleSources.length > 0 && (
        <div className="space-y-1 rounded-md border border-zinc-800 bg-zinc-950/30 p-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <Select
              aria-label={tr('实时告警来源', 'Live alert source')}
              value={selectedSourceID}
              onValueChange={setSelectedSourceID}
              options={sourceOptions}
              className="min-w-0 flex-1"
            />
            <Button
              variant="outline"
              size="sm"
              type="button"
              disabled={fetchingSample || !selectedSource}
              onClick={() => {
                if (selectedSource) onFetchSample(selectedSource);
              }}
            >
              {fetchingSample ? tr('获取中…', 'Fetching…') : tr('获取告警', 'Fetch alerts')}
            </Button>
          </div>
          <p className="text-[10px] text-text-faint">
            {tr(
              '从已配置的 Prometheus / Alertmanager 拉取活动告警，或从 Morse 告警库取最新告警，并转换为 Alertmanager 载荷填入下方。',
              'Fetch active alerts from a configured Prometheus / Alertmanager source, or the latest alerts from the Morse alert store, and fill an Alertmanager-shaped payload below.',
            )}
          </p>
          {sampleFetchError && (
            <p className="break-words text-[11px] text-red-300">{sampleFetchError}</p>
          )}
          {sampleFetchNotice && (
            <p className="break-words text-[11px] text-emerald-300">{sampleFetchNotice}</p>
          )}
        </div>
      )}
      {!sampleSourcesLoading && !sampleSourcesError && sampleSources.length === 0 && (
        <p className="text-[11px] text-text-faint">
          {tr(
            '未发现已配置的 Prometheus 或 Alertmanager 来源，可使用示例载荷或手动粘贴。',
            'No configured Prometheus or Alertmanager source was found; use the sample payload or paste JSON.',
          )}
        </p>
      )}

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

      {sample && sample.entries.length > 1 && (
        <div className="space-y-1 rounded-md border border-zinc-800 bg-zinc-950/30 p-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] font-medium text-text-muted">
              {tr('测试告警选择', 'Alert selection')}
            </span>
            <span className="text-[10px] text-text-faint">
              {tr(
                `已选 ${selectedAlertIndices.length} / ${sample.entries.length}`,
                `${selectedAlertIndices.length} / ${sample.entries.length} selected`,
              )}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="link"
              size="sm"
              type="button"
              onClick={() => onSelectedAlertsChange(sample.entries.map((entry) => entry.index))}
            >
              {tr('全选', 'Select all')}
            </Button>
            <Button
              variant="link"
              size="sm"
              type="button"
              onClick={() => onSelectedAlertsChange([])}
            >
              {tr('清空', 'Clear')}
            </Button>
          </div>
          <div className="max-h-40 space-y-0.5 overflow-y-auto pr-1">
            {sample.entries.map((entry) => {
              const selected = selectedAlertIndices.includes(entry.index);
              const primary = alertPrimaryText(entry.alert, entry.index);
              const secondary = alertSecondaryText(entry.alert, entry.index);
              return (
                <label
                  key={`${entry.index}-${String(entry.alert.fingerprint ?? '')}`}
                  className="flex cursor-pointer items-start gap-2 rounded px-1 py-1 text-[11px] hover:bg-zinc-800/50"
                >
                  <Checkbox
                    aria-label={tr(
                      `选择告警 ${entry.index + 1}: ${primary}`,
                      `Select alert ${entry.index + 1}: ${primary}`,
                    )}
                    checked={selected}
                    onCheckedChange={(checked) => {
                      const next = new Set(selectedAlertIndices);
                      if (checked) next.add(entry.index);
                      else next.delete(entry.index);
                      onSelectedAlertsChange(Array.from(next).sort((a, b) => a - b));
                    }}
                  />
                  <span className="min-w-0">
                    <span className="block truncate text-text">{primary}</span>
                    <span className="block truncate font-mono text-[10px] text-text-faint">
                      {secondary}
                    </span>
                  </span>
                </label>
              );
            })}
          </div>
        </div>
      )}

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
