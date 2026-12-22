import { useCallback, useEffect, useMemo, useState } from 'react';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';

import { Button, Checkbox, Input, Label, Select, Switch } from '@/components/ui';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { ApiError } from '@/api/client';
import { useI18n } from '@/i18n/locale';
import {
  createAlertBinding,
  fetchAlertBindingSamplePayload,
  getAlertBinding,
  getAlertBindingCapabilities,
  getAlertBindingFormFields,
  listAlertBindingSampleSources,
  listAlertBindingVersions,
  publishAlertBinding,
  rollbackAlertBinding,
  testSendAlertBinding,
  updateAlertBinding,
  type AlertBindingCapabilities,
  type AlertBindingDefinition,
  type AlertBindingLabelCondition,
  type AlertBindingPreviewResult,
  type AlertBindingVersion,
  type AlertSampleSource,
  type YidaFormField,
} from '@/api/alertBindings';
import { AlertBindingPreview } from './AlertBindingPreview';
import { AlertMappingRow } from './AlertMappingRow';
import { AlertSourcePanel } from './AlertSourcePanel';
import { buildAlertFieldOptions, filterAlertPayload, formatSampleValue, parseAlertSample } from './alertPaths';
import {
  applyFieldType,
  applySourceKind,
  buildBindingField,
  emptyFieldRow,
  fieldRowFrom,
  isBlankField,
  splitList,
  type FieldRow,
  type FieldSourceKind,
} from './alertMappingModel';
import { generateAlertColumnKey } from './alertColumns';

const DEFAULT_FIELD_TYPES = ['text', 'number', 'employee', 'multi_select', 'table', 'timestamp', 'json', 'rich_text', 'uuid'];
const LABEL_OPS = ['eq', 'ne', 'in', 'not_in', 'regex', 'exists'];
const EVENT_ACTIONS = ['start_instance', 'update_instance'];

type LabelRow = { path: string; op: string; value: string; values: string };
type DisplayColumnRow = {
  field: string;
  column_key: string;
  label_zh: string;
  label_en: string;
  render: string;
  position?: number;
};

function emptyLabelRow(): LabelRow {
  return { path: '', op: 'eq', value: '', values: '' };
}

function isBlankLabel(label: LabelRow): boolean {
  return !label.path.trim() && !label.value.trim() && !label.values.trim();
}

export function AlertBindingVersionsDialog({
  bindingKey,
  bindingName,
  onClose,
  onRolledBack,
}: {
  bindingKey: string;
  bindingName?: string;
  onClose(): void;
  onRolledBack?(): void | Promise<void>;
}) {
  const { tr } = useI18n();
  const { confirmAction, dialog } = useDialogs();
  const [versions, setVersions] = useState<AlertBindingVersion[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState<string | null>(null);
  const [ok, setOk] = useState<string | null>(null);
  const [busyVersion, setBusyVersion] = useState<number | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await listAlertBindingVersions(bindingKey);
      setVersions(res.items ?? []);
      setErr(null);
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [bindingKey]);

  useEffect(() => {
    void load();
  }, [load]);

  async function rollback(version: number) {
    if (busyVersion !== null) return;
    const confirmed = await confirmAction(
      tr(
        `回滚「${bindingName || bindingKey}」到版本 v${version}？当前生效版本将切换，历史版本不会被改写。`,
        `Roll back “${bindingName || bindingKey}” to version v${version}? The active version changes; history is not rewritten.`,
      ),
    );
    if (!confirmed) return;
    setBusyVersion(version);
    setErr(null);
    setOk(null);
    try {
      await rollbackAlertBinding(bindingKey, version);
      setOk(tr(`已回滚到 v${version}`, `Rolled back to v${version}`));
      await load();
      await onRolledBack?.();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setBusyVersion(null);
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={tr('版本历史', 'Version history')}
      size="lg"
      footer={
        <Button variant="ghost" size="sm" type="button" onClick={onClose}>
          {tr('关闭', 'Close')}
        </Button>
      }
    >
      <div className="space-y-3">
        {err && (
          <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
            {err}
          </div>
        )}
        {ok && (
          <div role="status" className="rounded-md border border-emerald-500/40 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-300">
            {ok}
          </div>
        )}
        {loading ? (
          <p className="py-6 text-center text-xs text-text-faint">{tr('加载中…', 'Loading…')}</p>
        ) : versions.length === 0 ? (
          <p className="py-6 text-center text-xs text-text-faint">
            {tr('尚未发布任何版本。', 'No versions published yet.')}
          </p>
        ) : (
          <div className="og-resource-table" data-variant="quiet">
            <table className="w-full text-xs">
              <thead>
                <tr>
                  <th>{tr('版本', 'Version')}</th>
                  <th>{tr('发布人', 'Published by')}</th>
                  <th>{tr('发布时间', 'Published at')}</th>
                  <th className="text-right">{tr('操作', 'Actions')}</th>
                </tr>
              </thead>
              <tbody>
                {versions.map((version) => (
                  <tr key={version.version}>
                    <td className="font-mono text-text">v{version.version}</td>
                    <td className="text-text-muted">{version.published_by || '—'}</td>
                    <td className="text-text-muted">
                      {version.published_at ? new Date(version.published_at).toLocaleString() : '—'}
                    </td>
                    <td className="text-right">
                      <Button
                        variant="outline"
                        size="sm"
                        type="button"
                        aria-label={tr(`回滚到版本 ${version.version}`, `Roll back to version ${version.version}`)}
                        disabled={busyVersion !== null}
                        onClick={() => void rollback(version.version)}
                      >
                        {tr('回滚', 'Roll back')}
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {dialog}
    </Modal>
  );
}

export function AlertBindingEditor({
  bindingKey,
  onClose,
  onSaved,
}: {
  bindingKey: string | null;
  onClose(): void;
  onSaved(): void | Promise<void>;
}) {
  const { tr } = useI18n();

  const [loading, setLoading] = useState(Boolean(bindingKey));
  const [createdKey, setCreatedKey] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [capabilities, setCapabilities] = useState<AlertBindingCapabilities>({
    apps: [],
    templates: [],
    field_types: [],
    timestamp_actions: [],
  });
  const [capabilitiesError, setCapabilitiesError] = useState<string | null>(null);
  const [formFields, setFormFields] = useState<YidaFormField[]>([]);
  const [formFieldsLoading, setFormFieldsLoading] = useState(false);
  const [formFieldsError, setFormFieldsError] = useState<string | null>(null);
  const [formFieldsLoadedFor, setFormFieldsLoadedFor] = useState('');
  const [samplePayloadText, setSamplePayloadText] = useState('');
  const [previewResult, setPreviewResult] = useState<AlertBindingPreviewResult | null>(null);
  const [publishedVersion, setPublishedVersion] = useState(0);
  const [selectedAlertState, setSelectedAlertState] = useState<{
    signature: string;
    indices: number[];
  }>({ signature: '', indices: [] });
  const [unmappedOpen, setUnmappedOpen] = useState(false);
  const [sampleSources, setSampleSources] = useState<AlertSampleSource[]>([]);
  const [sampleSourcesLoading, setSampleSourcesLoading] = useState(true);
  const [sampleSourcesError, setSampleSourcesError] = useState<string | null>(null);
  const [fetchingSample, setFetchingSample] = useState(false);
  const [sampleFetchError, setSampleFetchError] = useState<string | null>(null);
  const [sampleFetchNotice, setSampleFetchNotice] = useState<string | null>(null);

  const [key, setKey] = useState('');
  const [name, setName] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [priority, setPriority] = useState('10');
  const [receiver, setReceiver] = useState('');
  const [labels, setLabels] = useState<LabelRow[]>([]);
  const [app, setApp] = useState('');
  const [formUUID, setFormUUID] = useState('');
  const [messageTemplate, setMessageTemplate] = useState('');
  const [fields, setFields] = useState<FieldRow[]>([emptyFieldRow()]);
  const [firedAction, setFiredAction] = useState('');
  const [firedFields, setFiredFields] = useState('');
  const [firedMode, setFiredMode] = useState<'all' | 'selected'>('all');
  const [resolvedAction, setResolvedAction] = useState('');
  const [resolvedFields, setResolvedFields] = useState('');
  const [resolvedMode, setResolvedMode] = useState<'all' | 'selected'>('all');
  const [displayKind, setDisplayKind] = useState<'external_alert' | 'itsm_ticket'>('external_alert');
  const [displayPathPrefix, setDisplayPathPrefix] = useState('');
  const [displayPathPrefixSet, setDisplayPathPrefixSet] = useState(false);
  const [displayColumns, setDisplayColumns] = useState<DisplayColumnRow[]>([]);
  const [saving, setSaving] = useState(false);
  const [publishing, setPublishing] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [ok, setOk] = useState<string | null>(null);
  const [versionsOpen, setVersionsOpen] = useState(false);
  const editingKey = bindingKey ?? createdKey;
  const isCreate = !editingKey;

  const alertFieldOptions = buildAlertFieldOptions(samplePayloadText);
  const alertPathOptions = alertFieldOptions.map((option) => option.path);
  const parsedSamplePayload = useMemo(
    () => parseAlertSample(samplePayloadText),
    [samplePayloadText],
  );
  const sampleAlertEntries = useMemo(
    () => parsedSamplePayload?.entries ?? [],
    [parsedSamplePayload],
  );
  const alertSelectionSignature = useMemo(
    () =>
      sampleAlertEntries
        .map(
          ({ index, alert }) =>
            `${index}|${String(alert.fingerprint ?? '')}|${String(alert.startsAt ?? '')}|${String(alert.status ?? '')}|${JSON.stringify(alert.labels ?? {})}`,
        )
        .join('\n'),
    [sampleAlertEntries],
  );
  // Selection is keyed by the payload's alert signature: when a new payload
  // arrives, the newest alert is selected immediately (no effect round-trip
  // that could briefly filter the payload down to zero alerts).
  const selectedAlertIndices = useMemo(
    () =>
      selectedAlertState.signature === alertSelectionSignature
        ? selectedAlertState.indices
        : sampleAlertEntries.length > 0
          ? [0]
          : [],
    [selectedAlertState, alertSelectionSignature, sampleAlertEntries.length],
  );
  const setSelectedAlertIndices = (indices: number[]) => {
    setSelectedAlertState({ signature: alertSelectionSignature, indices });
  };
  const effectivePayloadText = useMemo(
    () => filterAlertPayload(samplePayloadText, selectedAlertIndices),
    [samplePayloadText, selectedAlertIndices],
  );
  const alertSelectionReason =
    parsedSamplePayload !== null && sampleAlertEntries.length === 0
      ? tr('样例载荷中没有告警', 'Sample payload contains no alerts')
      : sampleAlertEntries.length > 0 && selectedAlertIndices.length === 0
        ? tr('请至少选择一条告警', 'Select at least one alert')
        : undefined;
  const activeFormFields = formFieldsLoadedFor === formUUID.trim() ? formFields : [];
  const formFieldsStale = formFieldsLoadedFor !== '' && formFieldsLoadedFor !== formUUID.trim();

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const res = await listAlertBindingSampleSources();
        if (cancelled) return;
        setSampleSources(Array.isArray(res?.items) ? res.items : []);
        setSampleSourcesError(null);
      } catch (e) {
        if (cancelled) return;
        setSampleSources([]);
        setSampleSourcesError(e instanceof ApiError ? e.message : (e as Error).message);
      } finally {
        if (!cancelled) setSampleSourcesLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const caps = await getAlertBindingCapabilities();
        if (cancelled) return;
        setCapabilities({
          apps: Array.isArray(caps?.apps) ? caps.apps : [],
          templates: Array.isArray(caps?.templates) ? caps.templates : [],
          field_types: Array.isArray(caps?.field_types) ? caps.field_types : [],
          timestamp_actions: Array.isArray(caps?.timestamp_actions) ? caps.timestamp_actions : [],
        });
        setCapabilitiesError(null);
      } catch (e) {
        if (cancelled) return;
        setCapabilitiesError(e instanceof ApiError ? e.message : (e as Error).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!bindingKey) {
      setLoading(false);
      return;
    }
    let cancelled = false;
    void (async () => {
      setLoading(true);
      try {
        const detail = await getAlertBinding(bindingKey);
        if (cancelled) return;
        const definition =
          (detail.draft && Object.keys(detail.draft).length > 0 ? detail.draft : detail.definition) ?? {};
        setKey(detail.key);
        setName(detail.name ?? '');
        setEnabled(Boolean(detail.enabled));
        setPriority(String(detail.priority ?? 0));
        setReceiver(definition.match?.receiver ?? '');
        setLabels(
          (definition.match?.labels ?? []).map((condition) => ({
            path: condition.path ?? '',
            op: condition.op || 'eq',
            value:
              typeof condition.value === 'boolean'
                ? String(condition.value)
                : condition.value ?? '',
            values: (condition.values ?? []).join(', '),
          })),
        );
        setApp(definition.target?.app ?? '');
        const loadedFormUUID = definition.target?.form_uuid ?? '';
        setFormUUID(loadedFormUUID);
        if (loadedFormUUID.trim()) void loadFormFields(loadedFormUUID);
        setMessageTemplate(definition.target?.message_template ?? '');
        setFields((definition.fields ?? []).map(fieldRowFrom));
        const loadedFiredFields = definition.events?.fired?.fields ?? [];
        setFiredAction(definition.events?.fired?.action ?? '');
        setFiredFields(loadedFiredFields.join(', '));
        setFiredMode(loadedFiredFields.length > 0 ? 'selected' : 'all');
        const loadedResolvedFields = definition.events?.resolved?.fields ?? [];
        setResolvedAction(definition.events?.resolved?.action ?? '');
        setResolvedFields(loadedResolvedFields.join(', '));
        setResolvedMode(loadedResolvedFields.length > 0 ? 'selected' : 'all');
        setDisplayKind(
          definition.display?.federation_kind === 'itsm_ticket' ? 'itsm_ticket' : 'external_alert',
        );
        const pathPrefix = definition.display?.path_prefix;
        setDisplayPathPrefix(pathPrefix ?? '');
        setDisplayPathPrefixSet(pathPrefix !== undefined);
        setDisplayColumns(
          (definition.display?.columns ?? []).map((column) => ({
            field: column.field ?? '',
            column_key: column.column_key ?? '',
            label_zh: column.label_zh ?? '',
            label_en: column.label_en ?? '',
            render: column.render ?? '',
            position: typeof column.position === 'number' ? column.position : undefined,
          })),
        );
        setPreviewResult(null);
        setPublishedVersion(Number(detail.active_version ?? 0));
        setLoadError(null);
      } catch (e) {
        if (cancelled) return;
        setLoadError(e instanceof ApiError ? e.message : (e as Error).message);
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
    // Reload the binding only when the selected key changes; loadFormFields is
    // read from the current render and must not retrigger this effect.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [bindingKey]);

  async function loadFormFields(uuid = formUUID) {
    const trimmed = uuid.trim();
    if (!trimmed) {
      setFormFieldsError(tr('请先填写表单 UUID', 'Enter a form UUID first'));
      return;
    }
    if (formFieldsLoading) return;
    setFormFieldsLoading(true);
    setFormFieldsError(null);
    try {
      const res = await getAlertBindingFormFields(trimmed);
      setFormFields(Array.isArray(res?.fields) ? res.fields : []);
      setFormFieldsLoadedFor(trimmed);
    } catch (e) {
      setFormFields([]);
      setFormFieldsLoadedFor('');
      if (e instanceof ApiError) {
        if (e.status === 409 || e.code === 'yida_forms_not_configured') {
          setFormFieldsError(
            tr('未配置宜搭表单元数据源，请联系管理员配置', 'Yida form metadata source is not configured'),
          );
        } else if (e.status === 502) {
          setFormFieldsError(`${tr('宜搭表单字段查询失败：', 'Failed to load Yida fields: ')}${e.message}`);
        } else {
          setFormFieldsError(e.message);
        }
      } else {
        setFormFieldsError((e as Error).message);
      }
    } finally {
      setFormFieldsLoading(false);
    }
  }

  function handlePayloadChange(value: string) {
    setSamplePayloadText(value);
    setPreviewResult(null);
  }

  async function handleFetchSample(source: AlertSampleSource) {
    if (fetchingSample) return;
    setFetchingSample(true);
    setSampleFetchError(null);
    setSampleFetchNotice(null);
    try {
      const res = await fetchAlertBindingSamplePayload({
        source: source.kind,
        connection_id: source.connection_id ?? 0,
        receiver: receiver.trim(),
      });
      const payloadText =
        res?.payload === undefined || res?.payload === null
          ? ''
          : JSON.stringify(res.payload, null, 2);
      if (!payloadText) {
        throw new Error(tr('告警来源返回了空载荷', 'Alert source returned an empty payload'));
      }
      handlePayloadChange(payloadText);
      const count = Number(res?.alert_count ?? 0);
      const truncated = Number(res?.truncated ?? 0);
      const sourceName = res?.source?.name || source.name;
      const latest = (res?.source?.kind || source.kind) === 'latest_alert';
      if (count === 0) {
        setSampleFetchNotice(
          latest
            ? tr(
                `已从 ${sourceName} 获取，但告警库中没有告警`,
                `Fetched from ${sourceName}, but the alert store returned no alerts`,
              )
            : tr(
                `已从 ${sourceName} 获取，但当前没有活动告警`,
                `Fetched from ${sourceName}, but no active alerts were returned`,
              ),
        );
      } else if (truncated > 0) {
        setSampleFetchNotice(
          latest
            ? tr(
                `已从 ${sourceName} 获取 ${count} 条最新告警（已截断 ${truncated} 条）`,
                `Fetched ${count} latest alert(s) from ${sourceName} (${truncated} truncated)`,
              )
            : tr(
                `已从 ${sourceName} 获取 ${count} 条活动告警（已截断 ${truncated} 条）`,
                `Fetched ${count} active alert(s) from ${sourceName} (${truncated} truncated)`,
              ),
        );
      } else {
        setSampleFetchNotice(
          latest
            ? tr(
                `已从 ${sourceName} 获取 ${count} 条最新告警`,
                `Fetched ${count} latest alert(s) from ${sourceName}`,
              )
            : tr(
                `已从 ${sourceName} 获取 ${count} 条活动告警`,
                `Fetched ${count} active alert(s) from ${sourceName}`,
              ),
        );
      }
    } catch (e) {
      let message: string;
      if (e instanceof ApiError) {
        if (e.status === 409 || e.code === 'sample_source_not_configured') {
          message = tr(
            '该告警来源未配置或不可用，请检查连接配置',
            'This alert source is not configured or unavailable; check the connection',
          );
        } else if (e.status === 502) {
          message = `${tr('告警来源查询失败：', 'Failed to fetch alerts: ')}${e.message}`;
        } else if (e.status === 504) {
          message = `${tr('告警来源查询超时：', 'Alert source timed out: ')}${e.message}`;
        } else {
          message = e.message;
        }
      } else {
        message = (e as Error).message;
      }
      setSampleFetchError(message);
    } finally {
      setFetchingSample(false);
    }
  }

  function addYidaField(fieldID: string) {
    const match = activeFormFields.find((item) => item.field === fieldID);
    if (!match) return;
    const row: FieldRow = {
      ...emptyFieldRow(),
      field: match.field,
      label: match.label || match.field,
      label_en: match.label || match.field,
      type: match.type || 'text',
    };
    setFields((prev) => {
      if (prev.length === 1 && isBlankField(prev[0])) return [row];
      return [...prev, row];
    });
  }

  function applyYidaFieldToRow(index: number, fieldID: string, manual = false) {
    const match = activeFormFields.find((item) => item.field === fieldID);
    setFields((prev) =>
      prev.map((row, i) => {
        if (i !== index) return row;
        if (!match) {
          return { ...row, field: fieldID, targetManual: manual };
        }
        const next: FieldRow = {
          ...row,
          field: match.field,
          label: match.label || match.field,
          label_en: match.label || match.field,
          targetManual: manual,
        };
        return applyFieldType(next, match.type || 'text');
      }),
    );
  }

  function addAlertPathToMatch(path: string) {
    setLabels((prev) => [...prev, { ...emptyLabelRow(), path }]);
  }

  function addAlertPathField(path: string) {
    setFields((prev) => {
      const row: FieldRow = { ...emptyFieldRow(), sourceKind: 'alert_path', path };
      if (prev.length === 1 && isBlankField(prev[0])) return [row];
      return [...prev, row];
    });
  }

  function buildDefinition(): AlertBindingDefinition {
    const builtLabels: AlertBindingLabelCondition[] = labels
      .filter((row) => !isBlankLabel(row))
      .map((row) => {
        const path = row.path.trim();
        if (row.op === 'in' || row.op === 'not_in') {
          return { path, op: row.op, values: splitList(row.values) };
        }
        if (row.op === 'exists') {
          return { path, op: row.op, value: row.value === 'false' ? false : true };
        }
        return { path, op: row.op, value: row.value };
      });

    const match: NonNullable<AlertBindingDefinition['match']> = {};
    if (receiver.trim()) match.receiver = receiver.trim();
    if (builtLabels.length > 0) match.labels = builtLabels;

    const target: NonNullable<AlertBindingDefinition['target']> = {
      app: app.trim(),
      form_uuid: formUUID.trim(),
    };
    if (messageTemplate.trim()) target.message_template = messageTemplate.trim();

    // Rows without a target Yida field are unfinished editor state. Keeping
    // them out of preview/save/publish avoids opaque validation errors such as
    // "fields[32]: field is required".
    const builtFields = fields
      .filter((field) => !isBlankField(field) && field.field.trim() !== '')
      .map(buildBindingField);

    const fired: { action?: string; fields?: string[] } = {};
    if (firedAction) fired.action = firedAction;
    if (firedMode === 'selected') {
      const firedFieldList = splitList(firedFields);
      if (firedFieldList.length > 0) fired.fields = firedFieldList;
    }
    const resolvedSpec: { action?: string; fields?: string[] } = {};
    if (resolvedAction) resolvedSpec.action = resolvedAction;
    if (resolvedMode === 'selected') {
      const resolvedFieldList = splitList(resolvedFields);
      if (resolvedFieldList.length > 0) resolvedSpec.fields = resolvedFieldList;
    }

    const visibleColumns = displayColumns.filter((column) => column.field.trim());
    const usedPositions = new Set<number>();
    for (const column of visibleColumns) {
      if (typeof column.position === 'number') usedPositions.add(column.position);
    }
    let nextPosition = usedPositions.size > 0 ? Math.max(...usedPositions) + 1 : 0;
    const columns = visibleColumns.map((column) => {
      const fieldID = column.field.trim();
      let position: number;
      if (typeof column.position === 'number') {
        position = column.position;
      } else {
        while (usedPositions.has(nextPosition)) nextPosition += 1;
        position = nextPosition;
        nextPosition += 1;
      }
      usedPositions.add(position);
      const out: NonNullable<NonNullable<AlertBindingDefinition['display']>['columns']>[number] = {
        column_key: column.column_key.trim() || generateAlertColumnKey(key.trim() || 'binding', fieldID),
        field: fieldID,
        position,
      };
      if (column.label_zh.trim()) out.label_zh = column.label_zh.trim();
      if (column.label_en.trim()) out.label_en = column.label_en.trim();
      if (column.render) out.render = column.render;
      return out;
    });

    const display: NonNullable<AlertBindingDefinition['display']> = {
      federation_kind: displayKind,
      columns,
    };
    if (displayPathPrefixSet || displayPathPrefix.trim()) display.path_prefix = displayPathPrefix.trim();

    return {
      match,
      target,
      fields: builtFields,
      events: { fired, resolved: resolvedSpec },
      display,
    };
  }

  async function persistDraft(): Promise<string> {
    const draft = buildDefinition();
    const cleanName = name.trim();
    const parsedPriority = Number(priority);
    const cleanPriority = Number.isFinite(parsedPriority) ? parsedPriority : 0;
    if (editingKey) {
      await updateAlertBinding(editingKey, {
        name: cleanName,
        enabled,
        priority: cleanPriority,
        draft,
      });
      return editingKey;
    }
    const cleanKey = key.trim();
    if (!cleanKey) throw new Error(tr('绑定 Key 不能为空。', 'Binding key is required.'));
    await createAlertBinding({
      key: cleanKey,
      name: cleanName,
      enabled,
      priority: cleanPriority,
      draft,
    });
    // Create succeeded: switch the editor to edit mode so retries (e.g. a
    // failed publish after draft creation) update the existing binding
    // instead of re-POSTing and hitting a key conflict.
    setCreatedKey(cleanKey);
    return cleanKey;
  }

  async function handleSave() {
    if (saving || publishing) return;
    setSaving(true);
    setErr(null);
    setOk(null);
    try {
      await persistDraft();
      setOk(tr('草稿已保存', 'Draft saved'));
      await onSaved();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function handlePublish() {
    if (saving || publishing) return;
    setPublishing(true);
    setErr(null);
    setOk(null);
    try {
      const targetKey = await persistDraft();
      const published = await publishAlertBinding(targetKey);
      setPublishedVersion(Number(published.version ?? 0));
      setOk(tr('已发布', 'Published'));
      await onSaved();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setPublishing(false);
    }
  }

  const title = isCreate
    ? tr('新建告警表单映射', 'New alert form binding')
    : tr('编辑告警表单映射', 'Edit alert form binding');

  if (loading) {
    return (
      <Modal
        open
        onClose={onClose}
        title={title}
        size="xl"
        footer={
          <Button variant="ghost" size="sm" type="button" onClick={onClose}>
            {tr('取消', 'Cancel')}
          </Button>
        }
      >
        <p className="py-8 text-center text-xs text-text-faint">{tr('加载中…', 'Loading…')}</p>
      </Modal>
    );
  }

  if (loadError) {
    return (
      <Modal
        open
        onClose={onClose}
        title={title}
        size="xl"
        footer={
          <Button variant="ghost" size="sm" type="button" onClick={onClose}>
            {tr('关闭', 'Close')}
          </Button>
        }
      >
        <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
          {loadError}
        </div>
      </Modal>
    );
  }

  const typeOptions = Array.from(
    new Set([
      ...(capabilities.field_types.length > 0 ? capabilities.field_types : DEFAULT_FIELD_TYPES),
      ...fields.map((field) => field.type).filter(Boolean),
    ]),
  ).map((value) => ({ value, label: value }));

  const appOptions = Array.from(new Set([...capabilities.apps, app].filter(Boolean))).map((value) => ({
    value,
    label: value,
  }));
  const templateOptions = [
    { value: '', label: tr('不使用', 'None') },
    ...Array.from(new Set([...capabilities.templates, messageTemplate].filter(Boolean))).map((value) => ({
      value,
      label: value,
    })),
  ];
  const fieldTemplateOptions = [
    { value: '', label: tr('不使用', 'None') },
    ...Array.from(
      new Set([...capabilities.templates, ...fields.map((field) => field.template)].filter(Boolean)),
    ).map((value) => ({ value, label: value })),
  ];
  const opOptions = LABEL_OPS.map((value) => ({ value, label: value }));
  const eventActionOptions = [
    { value: '', label: tr('未指定', 'Unset') },
    ...Array.from(new Set([...EVENT_ACTIONS, firedAction, resolvedAction].filter(Boolean))).map((value) => ({
      value,
      label: value,
    })),
  ];
  const renderOptions = [
    { value: '', label: tr('默认', 'Default') },
    { value: 'text', label: 'text' },
    { value: 'time', label: 'time' },
    { value: 'badge', label: 'badge' },
    { value: 'link', label: 'link' },
  ];
  const displayKindOptions = [
    { value: 'external_alert', label: 'external_alert' },
    { value: 'itsm_ticket', label: 'itsm_ticket' },
  ];
  const existsOptions = [
    { value: 'true', label: 'true' },
    { value: 'false', label: 'false' },
  ];
  const alertPathSelectOptions = alertFieldOptions.map((option) => ({
    value: option.path,
    label: option.path === '.' ? tr('整条告警 (.)', 'Whole alert (.)') : option.path,
    keywords: `${option.path === '.' ? 'whole alert' : option.path} ${
      option.hasSample ? formatSampleValue(option.sampleValue, 120) : ''
    }`,
  }));
  const alertPathOptionsFor = (current: string) => {
    if (current && !alertPathOptions.includes(current)) {
      return [{ value: current, label: current }, ...alertPathSelectOptions];
    }
    return alertPathSelectOptions;
  };
  const fieldChoices = Array.from(
    new Map(fields.filter((field) => field.field.trim()).map((field) => [field.field.trim(), field])).entries(),
  );

  const nonBlankFields = fields.filter((field) => !isBlankField(field));
  const incompleteFields = nonBlankFields.filter((field) => !field.field.trim());
  const mappedTargetIDs = new Set(nonBlankFields.map((field) => field.field.trim()).filter(Boolean));
  const targetCounts = new Map<string, number>();
  for (const field of nonBlankFields) {
    const fieldID = field.field.trim();
    if (fieldID) targetCounts.set(fieldID, (targetCounts.get(fieldID) ?? 0) + 1);
  }
  const duplicateTargetIDs = new Set(
    Array.from(targetCounts.entries())
      .filter(([, count]) => count > 1)
      .map(([fieldID]) => fieldID),
  );
  const unmappedFields = activeFormFields.filter((field) => !mappedTargetIDs.has(field.field));
  const usedPaths = new Set<string>();
  for (const field of nonBlankFields) {
    if (field.sourceKind !== 'alert_path' && field.sourceKind !== 'offset_now') continue;
    if (field.type === 'uuid' && field.pathList) {
      for (const path of splitList(field.path)) usedPaths.add(path);
    } else if (field.path.trim()) {
      usedPaths.add(field.path.trim());
    }
  }
  const definitionIndexByRow = new Map<number, number>();
  let builtIndex = 0;
  fields.forEach((field, rowIndex) => {
    if (!isBlankField(field)) {
      definitionIndexByRow.set(rowIndex, builtIndex);
      builtIndex += 1;
    }
  });
  const previewItem = previewResult?.results.find((item) => item.matched) ?? previewResult?.results[0] ?? null;
  const mappingSummary =
    activeFormFields.length > 0
      ? tr(
          `已映射 ${mappedTargetIDs.size} / ${activeFormFields.length}`,
          `Mapped ${mappedTargetIDs.size} / ${activeFormFields.length}`,
        )
      : tr(`共 ${nonBlankFields.length} 条映射`, `${nonBlankFields.length} mapping(s)`);

  function updateLabel(index: number, patch: Partial<LabelRow>) {
    setLabels((prev) => prev.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  }

  function moveLabel(index: number, delta: number) {
    setLabels((prev) => {
      const next = [...prev];
      const target = index + delta;
      if (target < 0 || target >= next.length) return prev;
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
  }

  function updateField(index: number, patch: Partial<FieldRow>) {
    setFields((prev) => prev.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  }

  function changeFieldSourceKind(index: number, kind: FieldSourceKind) {
    setFields((prev) => prev.map((row, i) => (i === index ? applySourceKind(row, kind) : row)));
  }

  function changeFieldType(index: number, type: string) {
    setFields((prev) => prev.map((row, i) => (i === index ? applyFieldType(row, type) : row)));
  }

  function moveField(index: number, delta: number) {
    setFields((prev) => {
      const next = [...prev];
      const target = index + delta;
      if (target < 0 || target >= next.length) return prev;
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
  }

  function toggleDisplayField(field: FieldRow, checked: boolean) {
    const fieldID = field.field.trim();
    if (!fieldID) return;
    if (checked) {
      setDisplayColumns((prev) =>
        prev.some((column) => column.field === fieldID)
          ? prev
          : [
              ...prev,
              {
                field: fieldID,
                column_key: '',
                label_zh: field.label,
                label_en: field.label_en,
                render: '',
              },
            ],
      );
    } else {
      setDisplayColumns((prev) => prev.filter((column) => column.field !== fieldID));
    }
  }

  function updateDisplayColumn(index: number, patch: Partial<DisplayColumnRow>) {
    setDisplayColumns((prev) => prev.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  }

  function handleEventModeChange(
    mode: 'all' | 'selected',
    setMode: (mode: 'all' | 'selected') => void,
    currentFields: string,
    setFieldsValue: (value: string) => void,
  ) {
    if (mode === 'selected') {
      const existing = splitList(currentFields);
      if (existing.length === 0 && fieldChoices.length > 0) {
        setFieldsValue(fieldChoices.map(([fieldID]) => fieldID).join(', '));
      }
    }
    setMode(mode);
  }

  function toggleEventField(
    fieldID: string,
    checked: boolean,
    value: string,
    onChange: (next: string) => void,
  ) {
    const next = new Set(splitList(value));
    if (checked) next.add(fieldID);
    else next.delete(fieldID);
    onChange(Array.from(next).join(', '));
  }

  function renderEventEditor(
    eventKey: 'fired' | 'resolved',
    titleZh: string,
    titleEn: string,
    action: string,
    setAction: (value: string) => void,
    mode: 'all' | 'selected',
    setMode: (mode: 'all' | 'selected') => void,
    fieldsValue: string,
    setFieldsValue: (value: string) => void,
  ) {
    const selected = new Set(splitList(fieldsValue));
    const actionLabel =
      eventKey === 'fired' ? tr('触发事件动作', 'Fired action') : tr('恢复事件动作', 'Resolved action');
    const scopeLabel =
      eventKey === 'fired'
        ? tr('触发事件字段范围', 'Fired field scope')
        : tr('恢复事件字段范围', 'Resolved field scope');
    return (
      <div className="space-y-2 rounded-md border border-zinc-800 bg-zinc-900/30 p-3">
        <h5 className="text-xs font-semibold text-text-muted">{tr(titleZh, titleEn)}</h5>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div>
            <Label>{actionLabel}</Label>
            <Select
              aria-label={actionLabel}
              value={action}
              onValueChange={setAction}
              options={eventActionOptions}
              className="w-full"
            />
          </div>
          <div>
            <Label>{scopeLabel}</Label>
            <Select
              aria-label={scopeLabel}
              value={mode}
              onValueChange={(value) =>
                handleEventModeChange(
                  value as 'all' | 'selected',
                  setMode,
                  fieldsValue,
                  setFieldsValue,
                )
              }
              options={[
                { value: 'all', label: tr('全部字段', 'All fields') },
                { value: 'selected', label: tr('仅指定字段', 'Selected fields') },
              ]}
              className="w-full"
            />
          </div>
        </div>
        {mode === 'selected' && (
          <div className="space-y-1">
            {fieldChoices.length === 0 ? (
              <p className="text-[11px] text-text-faint">
                {tr('请先在字段映射中添加目标字段', 'Add mapped target fields first')}
              </p>
            ) : (
              <div className="flex flex-wrap gap-2">
                {fieldChoices.map(([fieldID, field]) => (
                  <label key={fieldID} className="flex items-center gap-1.5 text-[11px] text-text-muted">
                    <Checkbox
                      aria-label={tr(
                        `${eventKey === 'fired' ? '触发' : '恢复'}事件字段 ${fieldID}`,
                        `${eventKey === 'fired' ? 'Fired' : 'Resolved'} event field ${fieldID}`,
                      )}
                      checked={selected.has(fieldID)}
                      onCheckedChange={(checked) =>
                        toggleEventField(fieldID, checked, fieldsValue, setFieldsValue)
                      }
                    />
                    <span className="font-mono">{fieldID}</span>
                    {field.label && <span>· {field.label}</span>}
                  </label>
                ))}
              </div>
            )}
            {fieldChoices.length > 0 && selected.size === 0 && (
              <p className="text-[11px] text-amber-300">
                {tr('未选择字段时按全部字段处理', 'No fields selected; all fields will be used')}
              </p>
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <>
      <Modal
        open
        onClose={onClose}
        title={title}
        size="2xl"
        resizable
        footer={
          <div className="flex flex-wrap items-center justify-end gap-2">
            {editingKey && (
              <Button
                variant="outline"
                size="sm"
                type="button"
                disabled={saving || publishing}
                onClick={() => setVersionsOpen(true)}
              >
                {tr('版本与回滚', 'Versions & rollback')}
              </Button>
            )}
            <Button variant="ghost" size="sm" type="button" onClick={onClose} disabled={saving || publishing}>
              {tr('取消', 'Cancel')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              type="button"
              onClick={() => void handleSave()}
              disabled={saving || publishing}
            >
              {saving ? tr('保存中…', 'Saving…') : tr('保存草稿', 'Save draft')}
            </Button>
            <Button
              variant="primary"
              size="sm"
              type="button"
              onClick={() => void handlePublish()}
              disabled={saving || publishing}
            >
              {publishing ? tr('发布中…', 'Publishing…') : tr('发布', 'Publish')}
            </Button>
          </div>
        }
      >
        <div className="space-y-5">
          {err && (
            <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
              {err}
            </div>
          )}
          {ok && (
            <div role="status" className="rounded-md border border-emerald-500/40 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-300">
              {ok}
            </div>
          )}
          {capabilitiesError && (
            <div className="rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs text-amber-300">
              {tr('能力列表加载失败，可手动填写或稍后重试：', 'Capabilities failed to load; fill values manually or retry later: ')}
              {capabilitiesError}
            </div>
          )}

          <datalist id="ab-alert-paths">
            {alertPathOptions.map((path) => (
              <option key={path} value={path} />
            ))}
          </datalist>
          <datalist id="ab-yida-form-fields">
            {activeFormFields.map((field) => (
              <option key={field.field} value={field.field}>{field.label}</option>
            ))}
          </datalist>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('基本信息', 'Basic info')}
            </h4>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="ab-key">{tr('Key', 'Key')}</Label>
                <Input
                  id="ab-key"
                  value={key}
                  disabled={!isCreate}
                  onChange={(e) => setKey(e.target.value)}
                  className="font-mono"
                  placeholder="cgzair-prod-alerts"
                />
              </div>
              <div>
                <Label htmlFor="ab-name">{tr('名称', 'Name')}</Label>
                <Input id="ab-name" value={name} onChange={(e) => setName(e.target.value)} />
              </div>
              <div>
                <Label htmlFor="ab-priority">{tr('优先级', 'Priority')}</Label>
                <Input
                  id="ab-priority"
                  type="number"
                  value={priority}
                  onChange={(e) => setPriority(e.target.value)}
                />
              </div>
              <div className="flex items-end pb-1">
                <label className="flex items-center gap-2 text-xs text-text-muted">
                  <Switch checked={enabled} onCheckedChange={setEnabled} aria-label={tr('启用', 'Enabled')} />
                  {tr('启用', 'Enabled')}
                </label>
              </div>
            </div>
          </section>

          <section className="space-y-2">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('匹配规则', 'Match rules')}
            </h4>
            <div>
              <Label htmlFor="ab-receiver">{tr('Receiver', 'Receiver')}</Label>
              <Input
                id="ab-receiver"
                value={receiver}
                onChange={(e) => setReceiver(e.target.value)}
                placeholder="yida-cgzair"
              />
            </div>
            <div className="space-y-2">
              {labels.map((row, index) => (
                <div key={index} className="flex flex-wrap items-end gap-2 rounded-md border border-zinc-800 p-2">
                  <div className="min-w-[10rem] flex-1 space-y-1">
                    <Label>{tr('字段路径', 'Field path')}</Label>
                    {alertPathOptions.length > 0 && (
                      <Select
                        aria-label={tr(`选择条件告警字段 ${index + 1}`, `Pick condition alert field ${index + 1}`)}
                        value={row.path}
                        onValueChange={(value) => updateLabel(index, { path: value })}
                        options={alertPathOptionsFor(row.path)}
                        placeholder={tr('选择告警字段', 'Select alert field')}
                        searchable
                        className="w-full"
                      />
                    )}
                    <Input
                      aria-label={tr(`条件路径 ${index + 1}`, `Condition path ${index + 1}`)}
                      value={row.path}
                      list="ab-alert-paths"
                      onChange={(e) => updateLabel(index, { path: e.target.value })}
                      placeholder="labels.environment"
                      className="font-mono"
                    />
                  </div>
                  <div className="w-32">
                    <Label>{tr('操作', 'Op')}</Label>
                    <Select
                      aria-label={tr(`条件操作 ${index + 1}`, `Condition op ${index + 1}`)}
                      value={row.op}
                      onValueChange={(value) => updateLabel(index, { op: value })}
                      options={opOptions}
                      className="w-full"
                    />
                  </div>
                  {row.op === 'in' || row.op === 'not_in' ? (
                    <div className="min-w-[10rem] flex-1">
                      <Label>{tr('值列表（逗号分隔）', 'Values (comma separated)')}</Label>
                      <Input
                        aria-label={tr(`条件值列表 ${index + 1}`, `Condition values ${index + 1}`)}
                        value={row.values}
                        onChange={(e) => updateLabel(index, { values: e.target.value })}
                        placeholder="critical, important"
                      />
                    </div>
                  ) : row.op === 'exists' ? (
                    <div className="w-28">
                      <Label>{tr('值', 'Value')}</Label>
                      <Select
                        aria-label={tr(`条件值 ${index + 1}`, `Condition value ${index + 1}`)}
                        value={row.value === 'false' ? 'false' : 'true'}
                        onValueChange={(value) => updateLabel(index, { value })}
                        options={existsOptions}
                        className="w-full"
                      />
                    </div>
                  ) : (
                    <div className="min-w-[10rem] flex-1">
                      <Label>{tr('值', 'Value')}</Label>
                      <Input
                        aria-label={tr(`条件值 ${index + 1}`, `Condition value ${index + 1}`)}
                        value={row.value}
                        onChange={(e) => updateLabel(index, { value: e.target.value })}
                        placeholder="prod"
                      />
                    </div>
                  )}
                  <div className="flex gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      type="button"
                      aria-label={tr('上移条件', 'Move condition up')}
                      disabled={index === 0}
                      onClick={() => moveLabel(index, -1)}
                    >
                      <ArrowUp size={12} />
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      type="button"
                      aria-label={tr('下移条件', 'Move condition down')}
                      disabled={index === labels.length - 1}
                      onClick={() => moveLabel(index, 1)}
                    >
                      <ArrowDown size={12} />
                    </Button>
                    <Button
                      variant="dangerGhost"
                      size="sm"
                      type="button"
                      aria-label={tr('删除条件', 'Remove condition')}
                      onClick={() => setLabels((prev) => prev.filter((_, i) => i !== index))}
                    >
                      <Trash2 size={12} />
                    </Button>
                  </div>
                </div>
              ))}
              <div className="flex flex-wrap items-center gap-2">
                {alertPathSelectOptions.length > 0 && (
                  <Select
                    aria-label={tr('从样例载荷选择告警字段', 'Pick alert field from sample')}
                    value=""
                    onValueChange={(value) => {
                      if (value) addAlertPathToMatch(value);
                    }}
                    options={alertPathSelectOptions}
                    placeholder={tr('从样例载荷选择告警字段', 'Pick alert field from sample')}
                    searchable
                    className="w-64"
                  />
                )}
                <Button variant="outline" size="sm" type="button" onClick={() => setLabels([...labels, emptyLabelRow()])}>
                  <Plus size={12} />
                  {tr('新增条件', 'Add condition')}
                </Button>
              </div>
            </div>
          </section>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('目标与字段映射', 'Target & field mappings')}
            </h4>
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-[270px_minmax(0,1fr)]">
              <AlertSourcePanel
                payloadText={samplePayloadText}
                onPayloadChange={handlePayloadChange}
                fieldOptions={alertFieldOptions}
                usedPaths={usedPaths}
                onPickField={addAlertPathField}
                sampleSources={sampleSources}
                sampleSourcesLoading={sampleSourcesLoading}
                sampleSourcesError={sampleSourcesError}
                fetchingSample={fetchingSample}
                sampleFetchError={sampleFetchError}
                sampleFetchNotice={sampleFetchNotice}
                onFetchSample={(source) => void handleFetchSample(source)}
                selectedAlertIndices={selectedAlertIndices}
                onSelectedAlertsChange={setSelectedAlertIndices}
              />

              <div className="min-w-0 space-y-3">
                <section className="space-y-3 rounded-md border border-zinc-800 bg-zinc-900/30 p-3">
                  <h5 className="text-xs font-semibold text-text-muted">{tr('目标表单', 'Target form')}</h5>
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div>
                      <Label>{tr('宜搭应用', 'Yida app')}</Label>
                      <Select
                        aria-label={tr('宜搭应用', 'Yida app')}
                        value={app}
                        onValueChange={setApp}
                        options={appOptions}
                        placeholder={tr('选择应用', 'Select app')}
                        className="w-full"
                      />
                    </div>
                    <div>
                      <Label htmlFor="ab-form-uuid">{tr('表单 UUID', 'Form UUID')}</Label>
                      <div className="flex gap-2">
                        <Input
                          id="ab-form-uuid"
                          value={formUUID}
                          onChange={(e) => setFormUUID(e.target.value)}
                          onBlur={() => {
                            const trimmed = formUUID.trim();
                            if (trimmed && trimmed !== formFieldsLoadedFor && !formFieldsLoading) {
                              void loadFormFields(trimmed);
                            }
                          }}
                          className="font-mono"
                          placeholder="FORM-XXXX"
                        />
                        <Button
                          variant="outline"
                          size="sm"
                          type="button"
                          disabled={formFieldsLoading}
                          onClick={() => void loadFormFields()}
                        >
                          {formFieldsLoading
                            ? tr('加载中…', 'Loading…')
                            : tr('加载表单字段', 'Load form fields')}
                        </Button>
                      </div>
                      {formFieldsError && (
                        <p className="mt-1 text-[11px] text-amber-300">{formFieldsError}</p>
                      )}
                      {!formFieldsError && formFieldsLoadedFor && formFieldsLoadedFor === formUUID.trim() && (
                        <p className="mt-1 text-[11px] text-text-muted">
                          {tr(
                            `已加载 ${formFields.length} 个表单字段`,
                            `Loaded ${formFields.length} form fields`,
                          )}
                        </p>
                      )}
                      {!formFieldsError && formFieldsStale && (
                        <p className="mt-1 text-[11px] text-amber-300">
                          {tr('表单 UUID 已变化，请重新加载字段', 'Form UUID changed; reload fields')}
                        </p>
                      )}
                    </div>
                    <div className="sm:col-span-2">
                      <Label>{tr('默认消息模板', 'Default message template')}</Label>
                      <Select
                        aria-label={tr('默认消息模板', 'Default message template')}
                        value={messageTemplate}
                        onValueChange={setMessageTemplate}
                        options={templateOptions}
                        className="w-full"
                      />
                    </div>
                  </div>
                </section>

                <section className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-baseline gap-2">
                      <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
                        {tr('字段映射', 'Field mappings')}
                      </h4>
                      <span className="text-[11px] text-text-faint">{mappingSummary}</span>
                    </div>
                    <Button
                      variant="outline"
                      size="sm"
                      type="button"
                      onClick={() => setFields([...fields, emptyFieldRow()])}
                    >
                      <Plus size={12} />
                      {tr('新增映射', 'Add mapping')}
                    </Button>
                  </div>
                  {incompleteFields.length > 0 && (
                    <p className="text-[11px] text-amber-300">
                      {tr(
                        `有 ${incompleteFields.length} 条映射未选择目标宜搭字段，预览、保存和发布时会忽略这些行；请补全或删除。`,
                        `${incompleteFields.length} mapping row(s) have no target Yida field; preview, save and publish will ignore them. Fill in or remove them.`,
                      )}
                    </p>
                  )}
                  <div className="max-h-[32rem] space-y-2 overflow-y-auto pr-1">
                    {fields.length === 0 ? (
                      <p className="rounded-md border border-dashed border-zinc-800 px-3 py-4 text-center text-xs text-text-faint">
                        {tr(
                          '还没有字段映射。点击左侧告警字段或右上角“新增映射”开始配置。',
                          'No field mappings yet. Click an alert field on the left or use “Add mapping”.',
                        )}
                      </p>
                    ) : (
                      fields.map((field, index) => (
                        <AlertMappingRow
                          key={index}
                          index={index}
                          field={field}
                          formFields={activeFormFields}
                          alertFieldOptions={alertFieldOptions}
                          samplePayloadText={samplePayloadText}
                          previewItem={previewItem}
                          definitionIndex={definitionIndexByRow.get(index) ?? null}
                          duplicateTarget={Boolean(
                            field.field.trim() && duplicateTargetIDs.has(field.field.trim()),
                          )}
                          typeOptions={typeOptions}
                          templateOptions={fieldTemplateOptions}
                          onChange={(patch) => updateField(index, patch)}
                          onSourceKindChange={(kind) => changeFieldSourceKind(index, kind)}
                          onTypeChange={(type) => changeFieldType(index, type)}
                          onPickYidaField={(fieldID, manual) =>
                            applyYidaFieldToRow(index, fieldID, Boolean(manual))
                          }
                          onMove={(delta) => moveField(index, delta)}
                          onRemove={() => setFields((prev) => prev.filter((_, i) => i !== index))}
                          isFirst={index === 0}
                          isLast={index === fields.length - 1}
                        />
                      ))
                    )}
                  </div>
                  {activeFormFields.length > 0 && (
                    <div className="rounded-md border border-zinc-800 bg-zinc-900/20 p-2">
                      <div className="flex items-center justify-between gap-2">
                        <p className="text-[11px] text-text-muted">
                          {tr(
                            `未映射的宜搭字段 (${unmappedFields.length})`,
                            `Unmapped Yida fields (${unmappedFields.length})`,
                          )}
                        </p>
                        {unmappedFields.length > 0 && (
                          <Button
                            variant="ghost"
                            size="sm"
                            type="button"
                            aria-expanded={unmappedOpen}
                            onClick={() => setUnmappedOpen((value) => !value)}
                          >
                            {unmappedOpen ? tr('收起', 'Hide') : tr('展开', 'Show')}
                          </Button>
                        )}
                      </div>
                      {unmappedFields.length === 0 ? (
                        <p className="mt-1 text-[11px] text-text-faint">
                          {tr('全部字段已映射', 'All fields mapped')}
                        </p>
                      ) : (
                        unmappedOpen && (
                          <div className="mt-2 flex flex-wrap gap-1.5">
                            {unmappedFields.map((field) => (
                              <button
                                key={field.field}
                                type="button"
                                onClick={() => addYidaField(field.field)}
                                aria-label={tr(
                                  `添加未映射字段 ${field.field}`,
                                  `Add unmapped field ${field.field}`,
                                )}
                                className="rounded border border-zinc-700 px-2 py-1 text-[11px] hover:bg-zinc-800"
                              >
                                + {field.label || field.field}{' '}
                                <span className="font-mono text-text-faint">{field.field}</span>
                              </button>
                            ))}
                          </div>
                        )
                      )}
                    </div>
                  )}
                </section>
              </div>
            </div>
          </section>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('事件', 'Events')}
            </h4>
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
              {renderEventEditor(
                'fired',
                '触发事件',
                'Fired event',
                firedAction,
                setFiredAction,
                firedMode,
                setFiredMode,
                firedFields,
                setFiredFields,
              )}
              {renderEventEditor(
                'resolved',
                '恢复事件',
                'Resolved event',
                resolvedAction,
                setResolvedAction,
                resolvedMode,
                setResolvedMode,
                resolvedFields,
                setResolvedFields,
              )}
            </div>
          </section>

          <details className="rounded-md border border-zinc-800 bg-zinc-900/20 p-3">
            <summary className="cursor-pointer text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('展示列与联邦信息（高级）', 'Display columns & federation (advanced)')}
            </summary>
            <div className="mt-3 space-y-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <Label>{tr('联邦类型', 'Federation kind')}</Label>
                  <Select
                    aria-label={tr('联邦类型', 'Federation kind')}
                    value={displayKind}
                    onValueChange={(value) => setDisplayKind(value as 'external_alert' | 'itsm_ticket')}
                    options={displayKindOptions}
                    className="w-full"
                  />
                </div>
                <div>
                  <Label htmlFor="ab-display-prefix">{tr('路径前缀（可选）', 'Path prefix (optional)')}</Label>
                  <Input
                    id="ab-display-prefix"
                    value={displayPathPrefix}
                    onChange={(e) => setDisplayPathPrefix(e.target.value)}
                    placeholder="notify_data.yida_flow.data"
                    className="font-mono"
                  />
                </div>
              </div>

              <div>
                <p className="mb-1 text-[11px] text-text-muted">
                  {tr('从字段中选择要派生的展示列：', 'Select fields to derive display columns from:')}
                </p>
                {fieldChoices.length === 0 ? (
                  <p className="text-[11px] text-text-faint">
                    {tr('请先填写字段 ID，再勾选展示列。', 'Enter a field ID first, then choose display columns.')}
                  </p>
                ) : (
                  <div className="flex flex-wrap gap-3">
                    {fieldChoices.map(([fieldID, field]) => (
                      <label key={fieldID} className="flex items-center gap-1.5 text-xs text-text-muted">
                        <Checkbox
                          aria-label={tr(`展示列 ${fieldID}`, `Display column ${fieldID}`)}
                          checked={displayColumns.some((column) => column.field === fieldID)}
                          onCheckedChange={(checked) => toggleDisplayField(field, checked)}
                        />
                        <span className="font-mono text-[11px]">{fieldID}</span>
                        {field.label && <span>· {field.label}</span>}
                      </label>
                    ))}
                  </div>
                )}
              </div>

              {displayColumns.length > 0 && (
                <div className="og-resource-table" data-variant="quiet">
                  <table className="w-full text-xs">
                    <thead>
                      <tr>
                        <th>{tr('字段', 'Field')}</th>
                        <th>{tr('列 Key', 'Column key')}</th>
                        <th>{tr('标签', 'Labels')}</th>
                        <th>{tr('渲染', 'Render')}</th>
                        <th className="text-right">{tr('操作', 'Actions')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {displayColumns.map((column, index) => (
                        <tr key={`${column.field}-${index}`}>
                          <td className="font-mono text-[11px] text-text">{column.field || '—'}</td>
                          <td>
                            <Input
                              aria-label={tr(`展示列 Key ${index + 1}`, `Display column key ${index + 1}`)}
                              value={column.column_key}
                              onChange={(e) => updateDisplayColumn(index, { column_key: e.target.value })}
                              placeholder={tr('留空自动生成', 'Blank = auto')}
                              className="font-mono"
                            />
                          </td>
                          <td>
                            <div className="grid grid-cols-2 gap-1.5">
                              <Input
                                aria-label={tr(`展示列中文标签 ${index + 1}`, `Display column Chinese label ${index + 1}`)}
                                value={column.label_zh}
                                onChange={(e) => updateDisplayColumn(index, { label_zh: e.target.value })}
                                placeholder="中文"
                              />
                              <Input
                                aria-label={tr(`展示列英文标签 ${index + 1}`, `Display column English label ${index + 1}`)}
                                value={column.label_en}
                                onChange={(e) => updateDisplayColumn(index, { label_en: e.target.value })}
                                placeholder="English"
                              />
                            </div>
                          </td>
                          <td>
                            <Select
                              aria-label={tr(`展示列渲染 ${index + 1}`, `Display column render ${index + 1}`)}
                              value={column.render}
                              onValueChange={(value) => updateDisplayColumn(index, { render: value })}
                              options={renderOptions}
                              className="w-28"
                            />
                          </td>
                          <td className="text-right">
                            <Button
                              variant="dangerGhost"
                              size="sm"
                              type="button"
                              aria-label={tr('删除展示列', 'Remove display column')}
                              onClick={() => setDisplayColumns((prev) => prev.filter((_, i) => i !== index))}
                            >
                              <Trash2 size={12} />
                            </Button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </details>

          <section className="space-y-2">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('预览', 'Preview')}
            </h4>
            <p className="text-[11px] text-text-muted">
              {tr(
                '在左侧粘贴 Alertmanager webhook JSON 样例，调用 Morse 预览当前草稿的映射结果（不落库）。每行会显示对应的预览值或错误。测试发送会通过已发布版本在宜搭创建真实测试实例。',
                'Paste an Alertmanager webhook JSON sample on the left to preview the current draft through Morse (nothing is stored). Each row shows its preview value or errors. Send test creates a real Yida test instance through the published version.',
              )}
            </p>
            <AlertBindingPreview
              definition={buildDefinition()}
              payloadText={effectivePayloadText}
              onPayloadChange={handlePayloadChange}
              hidePayloadInput
              previewDisabledReason={alertSelectionReason}
              onResultChange={setPreviewResult}
              testSend={{
                disabledReason: !editingKey
                  ? tr('请先保存并发布绑定', 'Save and publish the binding first')
                  : publishedVersion <= 0
                    ? tr('请先发布绑定后再测试发送', 'Publish the binding before sending a test')
                    : parsedSamplePayload === null
                      ? samplePayloadText.trim() === ''
                        ? tr('请先填写或获取告警样例', 'Load or paste an alert sample first')
                        : undefined
                      : alertSelectionReason,
                publishedVersion,
                onSend: async (payload) => {
                  if (!editingKey) throw new Error(tr('绑定尚未保存', 'Binding has not been saved yet'));
                  return testSendAlertBinding(editingKey, payload);
                },
              }}
            />
          </section>
        </div>
      </Modal>
      {versionsOpen && editingKey && (
        <AlertBindingVersionsDialog
          bindingKey={editingKey}
          bindingName={name}
          onClose={() => setVersionsOpen(false)}
          onRolledBack={onSaved}
        />
      )}
    </>
  );
}
