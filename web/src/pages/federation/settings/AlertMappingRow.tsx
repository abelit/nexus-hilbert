import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, Trash2 } from 'lucide-react';

import { Button, Checkbox, Input, Label, Select } from '@/components/ui';
import type { AlertBindingPreviewResultItem, YidaFormField } from '@/api/alertBindings';
import { useI18n } from '@/i18n/locale';
import { formatSampleValue, resolveSamplePath, type AlertFieldOption } from './alertPaths';
import {
  parsePreviewFormData,
  previewErrorsForField,
  sourceKindOptionsForType,
  splitList,
  type FieldRow,
  type FieldSourceKind,
} from './alertMappingModel';

const SOURCE_KIND_LABELS: Record<FieldSourceKind, { zh: string; en: string }> = {
  alert_path: { zh: '告警字段', en: 'Alert field' },
  constant: { zh: '固定值', en: 'Constant' },
  template: { zh: '模板表达式', en: 'Template expression' },
  now: { zh: '当前时间', en: 'Now' },
  offset_now: { zh: '时间偏移', en: 'Offset from now' },
  rich_text_template: { zh: '富文本模板', en: 'Rich-text template' },
};

export function AlertMappingRow({
  index,
  field,
  formFields,
  alertFieldOptions,
  samplePayloadText,
  previewItem,
  definitionIndex,
  duplicateTarget,
  typeOptions,
  templateOptions,
  onChange,
  onSourceKindChange,
  onTypeChange,
  onPickYidaField,
  onMove,
  onRemove,
  isFirst,
  isLast,
}: {
  index: number;
  field: FieldRow;
  formFields: YidaFormField[];
  alertFieldOptions: AlertFieldOption[];
  samplePayloadText: string;
  previewItem: AlertBindingPreviewResultItem | null;
  definitionIndex: number | null;
  duplicateTarget: boolean;
  typeOptions: { value: string; label: string }[];
  templateOptions: { value: string; label: string }[];
  onChange(patch: Partial<FieldRow>): void;
  onSourceKindChange(kind: FieldSourceKind): void;
  onTypeChange(type: string): void;
  onPickYidaField(fieldID: string, manual?: boolean): void;
  onMove(delta: number): void;
  onRemove(): void;
  isFirst: boolean;
  isLast: boolean;
}) {
  const { tr } = useI18n();
  const fieldID = field.field.trim();
  const yidaMetadata = formFields.find((item) => item.field === fieldID);

  const sourceKindOptions = sourceKindOptionsForType(field.type, field.sourceKind).map((kind) => ({
    value: kind,
    label: tr(SOURCE_KIND_LABELS[kind].zh, SOURCE_KIND_LABELS[kind].en),
  }));

  const alertPathOptions = (() => {
    const list = alertFieldOptions.map((option) => ({
      value: option.path,
      label: option.path === '.' ? tr('整条告警 (.)', 'Whole alert (.)') : option.path,
      keywords: `${option.path === '.' ? 'whole alert' : option.path} ${
        option.hasSample ? formatSampleValue(option.sampleValue, 120) : ''
      }`,
    }));
    if (field.path.trim() && !list.some((option) => option.value === field.path.trim())) {
      list.unshift({ value: field.path.trim(), label: field.path.trim(), keywords: field.path.trim() });
    }
    return list;
  })();

  const yidaOptions = (() => {
    const map = new Map<string, { value: string; label: string; keywords: string }>();
    for (const item of formFields) {
      map.set(item.field, {
        value: item.field,
        label: `${item.label || item.field} (${item.field})`,
        keywords: `${item.field} ${item.label || ''} ${item.type || ''}`,
      });
    }
    if (fieldID && !map.has(fieldID)) {
      map.set(fieldID, {
        value: fieldID,
        label: `${field.label || fieldID} (${fieldID})`,
        keywords: `${fieldID} ${field.label || ''}`,
      });
    }
    return Array.from(map.values());
  })();

  const showPathInput = field.pathManual || alertPathOptions.length === 0;
  const showYidaInput = field.targetManual || formFields.length === 0;

  const samplePath =
    field.type === 'uuid' && field.pathList ? splitList(field.path)[0] ?? '' : field.path.trim();
  const sampleResolution =
    field.sourceKind === 'alert_path' || field.sourceKind === 'offset_now'
      ? resolveSamplePath(samplePayloadText, samplePath)
      : null;

  let sourceHint: { text: string; tone: 'muted' | 'warn' } | null = null;
  if (field.sourceKind === 'alert_path' || field.sourceKind === 'offset_now') {
    if (!samplePath) {
      if (field.sourceKind === 'offset_now') {
        sourceHint = {
          text: tr('请选择偏移秒数字段', 'Select an offset field (seconds)'),
          tone: 'warn',
        };
      }
    } else if (samplePayloadText.trim()) {
      if (!sampleResolution?.validPayload) {
        sourceHint = { text: tr('样例载荷 JSON 无效', 'Sample JSON is invalid'), tone: 'warn' };
      } else if (!sampleResolution.found) {
        sourceHint = { text: tr('样例载荷中未找到该字段', 'Field not found in sample'), tone: 'warn' };
      } else {
        sourceHint = {
          text:
            field.sourceKind === 'offset_now'
              ? tr(
                  `样例偏移：${formatSampleValue(sampleResolution.value, 80)} 秒`,
                  `Sample offset: ${formatSampleValue(sampleResolution.value, 80)}s`,
                )
              : tr(
                  `示例：${formatSampleValue(sampleResolution.value, 80)}`,
                  `Sample: ${formatSampleValue(sampleResolution.value, 80)}`,
                ),
          tone: 'muted',
        };
      }
    }
  } else if (field.sourceKind === 'constant') {
    sourceHint = {
      text: tr(`固定值：${field.value || '—'}`, `Constant: ${field.value || '—'}`),
      tone: 'muted',
    };
  } else if (field.sourceKind === 'template') {
    sourceHint = {
      text: tr(
        `模板：${field.value_template || '—'}`,
        `Template: ${field.value_template || '—'}`,
      ),
      tone: 'muted',
    };
  } else if (field.sourceKind === 'rich_text_template') {
    sourceHint = field.template.trim()
      ? {
          text: tr(`模板：${field.template}`, `Template: ${field.template}`),
          tone: 'muted',
        }
      : {
          text: tr('请选择富文本模板', 'Select a rich-text template'),
          tone: 'warn',
        };
  }

  const formData = parsePreviewFormData(previewItem?.form_data_json);
  const previewActive = previewItem?.matched === true;
  const hasPreviewValue = Boolean(
    previewActive &&
      formData &&
      fieldID &&
      Object.prototype.hasOwnProperty.call(formData, fieldID),
  );
  const previewValue = hasPreviewValue ? formData?.[fieldID] : undefined;
  const rowPreviewErrors = previewActive
    ? previewErrorsForField(previewItem?.errors, fieldID, definitionIndex)
    : [];

  const renderAlertPathPicker = (ariaLabel: string) => (
    <div className="flex min-w-[10rem] flex-1 items-center gap-1">
      {!showPathInput ? (
        <Select
          aria-label={ariaLabel}
          value={field.path}
          onValueChange={(value) => onChange({ path: value, pathManual: false })}
          options={alertPathOptions}
          placeholder={tr('选择告警字段', 'Select alert field')}
          searchable
          className="w-full"
        />
      ) : (
        <Input
          aria-label={tr(`路径 ${index + 1}`, `Path ${index + 1}`)}
          value={field.path}
          list="ab-alert-paths"
          onChange={(e) => onChange({ path: e.target.value, pathManual: true })}
          placeholder={field.pathList ? 'fingerprint, startsAt' : 'annotations.title'}
          className="font-mono"
        />
      )}
      {alertPathOptions.length > 0 && (
        <Button
          variant="ghost"
          size="sm"
          type="button"
          onClick={() => onChange({ pathManual: !showPathInput })}
        >
          {showPathInput ? tr('选择', 'Pick') : tr('手动', 'Manual')}
        </Button>
      )}
    </div>
  );

  return (
    <div
      role="group"
      aria-label={tr(`字段映射 ${index + 1}`, `Field mapping ${index + 1}`)}
      className="space-y-2 rounded-md border border-zinc-800 bg-zinc-900/30 p-3"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="font-mono text-[11px] text-text-faint">#{index + 1}</span>
          <span className="truncate text-xs text-text-muted">
            {field.label || fieldID || tr('未配置', 'Not configured')}
          </span>
          {fieldID && <span className="truncate font-mono text-[10px] text-text-faint">{fieldID}</span>}
        </div>
        <div className="flex shrink-0 gap-1">
          <Button
            variant="ghost"
            size="sm"
            type="button"
            aria-label={tr('上移字段', 'Move field up')}
            disabled={isFirst}
            onClick={() => onMove(-1)}
          >
            <ArrowUp size={12} />
          </Button>
          <Button
            variant="ghost"
            size="sm"
            type="button"
            aria-label={tr('下移字段', 'Move field down')}
            disabled={isLast}
            onClick={() => onMove(1)}
          >
            <ArrowDown size={12} />
          </Button>
          <Button
            variant="dangerGhost"
            size="sm"
            type="button"
            aria-label={tr('删除字段', 'Remove field')}
            onClick={onRemove}
          >
            <Trash2 size={12} />
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-2 lg:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] lg:items-start">
        <div className="min-w-0 space-y-1">
          <Label>{tr('来源', 'Source')}</Label>
          <div className="flex flex-wrap items-start gap-1.5">
            <Select
              aria-label={tr(`来源类型 ${index + 1}`, `Source kind ${index + 1}`)}
              value={field.sourceKind}
              onValueChange={(value) => onSourceKindChange(value as FieldSourceKind)}
              options={sourceKindOptions}
              className="w-[9rem] shrink-0"
            />
            {field.sourceKind === 'alert_path' && renderAlertPathPicker(
              tr(`选择告警字段路径 ${index + 1}`, `Pick alert field path ${index + 1}`),
            )}
            {field.sourceKind === 'offset_now' && renderAlertPathPicker(
              tr(`选择偏移告警字段 ${index + 1}`, `Pick offset alert field ${index + 1}`),
            )}
            {field.sourceKind === 'constant' && (
              <Input
                aria-label={tr(`常量值 ${index + 1}`, `Constant value ${index + 1}`)}
                value={field.value}
                onChange={(e) => onChange({ value: e.target.value })}
                placeholder={tr('JSON 值，如 "固定文本" 或 0', 'JSON value, e.g. "text" or 0')}
                className="min-w-[10rem] flex-1 font-mono"
              />
            )}
            {field.sourceKind === 'template' && (
              <Input
                aria-label={tr(`值模板 ${index + 1}`, `Value template ${index + 1}`)}
                value={field.value_template}
                onChange={(e) => onChange({ value_template: e.target.value })}
                placeholder="{{ alert | labels_annotations_kv }}"
                className="min-w-[10rem] flex-1 font-mono"
              />
            )}
            {field.sourceKind === 'rich_text_template' && (
              <Select
                aria-label={tr(`富文本模板 ${index + 1}`, `Rich text template ${index + 1}`)}
                value={field.template}
                onValueChange={(value) => onChange({ template: value })}
                options={templateOptions}
                className="min-w-[10rem] flex-1"
              />
            )}
            {field.sourceKind === 'now' && (
              <span className="flex h-8 items-center text-[11px] text-text-muted">
                {tr('写入当前时间（毫秒时间戳）', 'Writes current time (ms)')}
              </span>
            )}
          </div>
          {sourceHint && (
            <p
              className={`min-h-[1rem] break-words text-[11px] ${
                sourceHint.tone === 'warn' ? 'text-amber-300' : 'text-text-faint'
              }`}
            >
              {sourceHint.text}
            </p>
          )}
        </div>

        <div
          className="hidden items-center pt-5 text-text-faint lg:flex"
          aria-hidden="true"
        >
          →
        </div>

        <div className="min-w-0 space-y-1">
          <Label>{tr('目标宜搭字段', 'Target Yida field')}</Label>
          <div className="flex items-start gap-1">
            {!showYidaInput ? (
              <Select
                aria-label={tr(`选择宜搭字段 ${index + 1}`, `Pick Yida field ${index + 1}`)}
                value={field.field}
                onValueChange={(value) => onPickYidaField(value, false)}
                options={yidaOptions}
                placeholder={tr('选择宜搭字段', 'Select Yida field')}
                searchable
                className="w-full"
              />
            ) : (
              <Input
                aria-label={tr(`字段 ID ${index + 1}`, `Field ID ${index + 1}`)}
                value={field.field}
                list="ab-yida-form-fields"
                onChange={(e) => {
                  const value = e.target.value;
                  const match = formFields.find((item) => item.field === value);
                  if (match && value !== field.field) onPickYidaField(value, true);
                  else onChange({ field: value, targetManual: true });
                }}
                placeholder="textField_xxx"
                className="font-mono"
              />
            )}
            {formFields.length > 0 && (
              <Button
                variant="ghost"
                size="sm"
                type="button"
                onClick={() => onChange({ targetManual: !showYidaInput })}
              >
                {showYidaInput ? tr('选择', 'Pick') : tr('手动', 'Manual')}
              </Button>
            )}
          </div>
          {yidaMetadata && (
            <p className="text-[11px] text-text-faint">
              {yidaMetadata.label || yidaMetadata.field} · <span className="font-mono">{yidaMetadata.field}</span>
              {yidaMetadata.type ? ` · ${yidaMetadata.type}` : ''}
            </p>
          )}
          {!fieldID && (
            <p className="text-[11px] text-amber-300">
              {tr(
                '请选择目标宜搭字段，否则该行会被忽略',
                'Select a target Yida field or this row will be ignored',
              )}
            </p>
          )}
          {duplicateTarget && (
            <p className="text-[11px] text-red-300">
              {tr('目标字段重复映射', 'Duplicate target field mapping')}
            </p>
          )}
          {field.required && field.default.trim() && (
            <p className="text-[11px] text-red-300">
              {tr('必填字段不能同时设置默认值', 'Required cannot be combined with default')}
            </p>
          )}
          {rowPreviewErrors.map((message, errorIndex) => (
            <p key={`preview-error-${errorIndex}`} className="break-words text-[11px] text-red-300">
              {tr('预览错误：', 'Preview error: ')}
              {message}
            </p>
          ))}
          {rowPreviewErrors.length === 0 && previewActive && fieldID && (
            hasPreviewValue ? (
              <p className="break-words text-[11px] text-text-muted">
                {tr('预览值：', 'Preview value: ')}
                {formatSampleValue(previewValue, 120)}
              </p>
            ) : (
              <p className="text-[11px] text-text-faint">
                {tr('预览：该字段未写入', 'Preview: field not written')}
              </p>
            )
          )}
        </div>
      </div>

      <div className="flex items-center justify-between gap-2">
        <Button
          variant="ghost"
          size="sm"
          type="button"
          aria-expanded={field.advancedOpen}
          onClick={() => onChange({ advancedOpen: !field.advancedOpen })}
        >
          {field.advancedOpen ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
          {tr('高级设置', 'Advanced settings')}
        </Button>
      </div>

      {field.advancedOpen && (
        <div className="grid grid-cols-1 gap-2 rounded bg-zinc-950/40 p-2 sm:grid-cols-2">
          <div>
            <Label>{tr('中文标签', 'Chinese label')}</Label>
            <Input
              aria-label={tr(`中文标签 ${index + 1}`, `Chinese label ${index + 1}`)}
              value={field.label}
              onChange={(e) => onChange({ label: e.target.value })}
              placeholder="告警标题"
            />
          </div>
          <div>
            <Label>{tr('英文标签', 'English label')}</Label>
            <Input
              aria-label={tr(`英文标签 ${index + 1}`, `English label ${index + 1}`)}
              value={field.label_en}
              onChange={(e) => onChange({ label_en: e.target.value })}
              placeholder="Alert title"
            />
          </div>
          <div>
            <Label>{tr('字段类型', 'Field type')}</Label>
            <Select
              aria-label={tr(`字段类型 ${index + 1}`, `Field type ${index + 1}`)}
              value={field.type}
              onValueChange={onTypeChange}
              options={typeOptions}
              className="w-full"
            />
          </div>
          <div>
            <Label>{tr('默认值（JSON）', 'Default (JSON)')}</Label>
            <Input
              aria-label={tr(`默认值 ${index + 1}`, `Default ${index + 1}`)}
              value={field.default}
              onChange={(e) => onChange({ default: e.target.value })}
              placeholder={tr('JSON 值，如 "No Summary Provided"', 'JSON value, e.g. "No Summary Provided"')}
              className="font-mono"
            />
          </div>
          <div className="flex flex-wrap items-center gap-4 sm:col-span-2">
            <label className="flex items-center gap-1.5 text-[11px] text-text-muted">
              <Checkbox
                aria-label={tr(`必填 ${index + 1}`, `Required ${index + 1}`)}
                checked={field.required}
                onCheckedChange={(checked) => onChange({ required: checked })}
              />
              {tr('必填', 'Required')}
            </label>
            {field.type === 'uuid' && (
              <label className="flex items-center gap-1.5 text-[11px] text-text-muted">
                <Checkbox
                  aria-label={tr(`路径列表 ${index + 1}`, `Path list ${index + 1}`)}
                  checked={field.pathList}
                  onCheckedChange={(checked) => onChange({ pathList: checked })}
                />
                {tr('路径列表', 'Path list')}
              </label>
            )}
          </div>
          {field.type === 'rich_text' && field.sourceKind !== 'rich_text_template' && (
            <div className="sm:col-span-2">
              <Label>{tr('富文本模板（路径为空时回退）', 'Rich-text template (fallback when path is empty)')}</Label>
              <Select
                aria-label={tr(`富文本模板 ${index + 1}`, `Rich text template ${index + 1}`)}
                value={field.template}
                onValueChange={(value) => onChange({ template: value })}
                options={templateOptions}
                className="w-full"
              />
            </div>
          )}
        </div>
      )}
    </div>
  );
}
