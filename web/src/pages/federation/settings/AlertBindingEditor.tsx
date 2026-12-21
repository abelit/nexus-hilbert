import { useCallback, useEffect, useState } from 'react';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';

import { Button, Checkbox, Input, Label, Select, Switch } from '@/components/ui';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { ApiError } from '@/api/client';
import { useI18n } from '@/i18n/locale';
import {
  createAlertBinding,
  getAlertBinding,
  getAlertBindingCapabilities,
  getAlertBindingFormFields,
  listAlertBindingVersions,
  publishAlertBinding,
  rollbackAlertBinding,
  updateAlertBinding,
  type AlertBindingCapabilities,
  type AlertBindingDefinition,
  type AlertBindingField,
  type AlertBindingLabelCondition,
  type AlertBindingVersion,
  type YidaFormField,
} from '@/api/alertBindings';
import { AlertBindingPreview } from './AlertBindingPreview';
import { generateAlertColumnKey } from './alertColumns';
import { extractAlertPaths } from './alertPaths';

const DEFAULT_FIELD_TYPES = ['text', 'number', 'employee', 'multi_select', 'table', 'timestamp', 'json', 'rich_text', 'uuid'];
const DEFAULT_TIMESTAMP_ACTIONS = ['now', 'offset_now'];
const LABEL_OPS = ['eq', 'ne', 'in', 'not_in', 'regex', 'exists'];
const EVENT_ACTIONS = ['start_instance', 'update_instance'];

type LabelRow = { path: string; op: string; value: string; values: string };
type FieldRow = {
  field: string;
  label: string;
  label_en: string;
  type: string;
  path: string;
  pathList: boolean;
  value: string;
  value_template: string;
  default: string;
  required: boolean;
  action: string;
  template: string;
};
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

function emptyFieldRow(): FieldRow {
  return {
    field: '',
    label: '',
    label_en: '',
    type: 'text',
    path: '',
    pathList: false,
    value: '',
    value_template: '',
    default: '',
    required: false,
    action: '',
    template: '',
  };
}

// Field value/default are edited as raw JSON text so their JSON type and
// presence round-trip exactly (e.g. "" vs absent, 0 vs "0", false vs "false").
// Blank input means the key is unset.
function jsonToFieldText(value: unknown): string {
  if (value === undefined) return '';
  const text = JSON.stringify(value);
  return text === undefined ? '' : text;
}

function parseFieldText(text: string): unknown {
  const trimmed = text.trim();
  if (trimmed === '') return undefined;
  try {
    return JSON.parse(trimmed);
  } catch {
    // Fall back to a plain string so free-form typing stays usable.
    return text;
  }
}

function splitList(text: string): string[] {
  return text
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function fieldRowFrom(field: AlertBindingField): FieldRow {
  return {
    field: field.field ?? '',
    label: field.label ?? '',
    label_en: field.label_en ?? '',
    type: field.type || 'text',
    path: Array.isArray(field.path) ? field.path.join(', ') : typeof field.path === 'string' ? field.path : '',
    pathList: Array.isArray(field.path),
    value: jsonToFieldText(field.value),
    value_template: field.value_template ?? '',
    default: jsonToFieldText(field.default),
    required: Boolean(field.required),
    action: field.action ?? '',
    template: field.template ?? '',
  };
}

function isBlankField(field: FieldRow): boolean {
  return (
    !field.field.trim() &&
    !field.label.trim() &&
    !field.path.trim() &&
    !field.value.trim() &&
    !field.value_template.trim() &&
    !field.default.trim() &&
    !field.template.trim()
  );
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
  const [resolvedAction, setResolvedAction] = useState('');
  const [resolvedFields, setResolvedFields] = useState('');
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
        setFiredAction(definition.events?.fired?.action ?? '');
        setFiredFields((definition.events?.fired?.fields ?? []).join(', '));
        setResolvedAction(definition.events?.resolved?.action ?? '');
        setResolvedFields((definition.events?.resolved?.fields ?? []).join(', '));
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

  function addYidaField(fieldID: string) {
    const match = formFields.find((item) => item.field === fieldID);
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

  function applyYidaFieldToRow(index: number, fieldID: string) {
    const match = formFields.find((item) => item.field === fieldID);
    if (!match) {
      updateField(index, { field: fieldID });
      return;
    }
    updateField(index, {
      field: match.field,
      label: match.label || match.field,
      label_en: match.label || match.field,
      type: match.type || 'text',
    });
  }

  function addAlertPathToMatch(path: string) {
    setLabels((prev) => [...prev, { ...emptyLabelRow(), path }]);
  }

  function addAlertPathField(path: string) {
    setFields((prev) => {
      const row = { ...emptyFieldRow(), path };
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

    const builtFields: AlertBindingField[] = fields
      .filter((field) => !isBlankField(field))
      .map((field) => {
        const type = field.type || 'text';
        const action = type === 'timestamp' ? field.action.trim() : '';
        const isNow = action === 'now';
        const isOffset = action === 'offset_now';
        const out: AlertBindingField = { field: field.field.trim(), type };
        if (field.label.trim()) out.label = field.label.trim();
        if (field.label_en.trim()) out.label_en = field.label_en.trim();
        if (!isNow && field.path.trim()) {
          out.path = type === 'uuid' && field.pathList ? splitList(field.path) : field.path.trim();
        }
        if (!isNow && !isOffset) {
          const value = parseFieldText(field.value);
          if (value !== undefined) out.value = value;
        }
        if (!isNow && !isOffset && field.value_template.trim()) out.value_template = field.value_template;
        const defaultValue = parseFieldText(field.default);
        if (defaultValue !== undefined) out.default = defaultValue;
        if (field.required) out.required = true;
        if (action) out.action = action;
        if (type === 'rich_text' && field.template.trim()) out.template = field.template.trim();
        return out;
      });

    const fired: { action?: string; fields?: string[] } = {};
    if (firedAction) fired.action = firedAction;
    const firedFieldList = splitList(firedFields);
    if (firedFieldList.length > 0) fired.fields = firedFieldList;
    const resolvedSpec: { action?: string; fields?: string[] } = {};
    if (resolvedAction) resolvedSpec.action = resolvedAction;
    const resolvedFieldList = splitList(resolvedFields);
    if (resolvedFieldList.length > 0) resolvedSpec.fields = resolvedFieldList;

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
      await publishAlertBinding(targetKey);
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

  const actionOptions = Array.from(
    new Set([
      ...(capabilities.timestamp_actions.length > 0
        ? capabilities.timestamp_actions
        : DEFAULT_TIMESTAMP_ACTIONS),
      ...fields.map((field) => field.action).filter(Boolean),
    ]),
  );
  const timestampActionOptions = [
    { value: '', label: tr('默认', 'Default') },
    ...actionOptions.map((value) => ({ value, label: value })),
  ];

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
  const alertPathOptions = extractAlertPaths(samplePayloadText);
  const alertPathSelectOptions = alertPathOptions.map((path) => ({ value: path, label: path }));
  const yidaFieldSelectOptions = formFields.map((field) => ({
    value: field.field,
    label: `${field.label || field.field} (${field.field})`,
    keywords: `${field.field} ${field.label || ''} ${field.type || ''}`,
  }));
  const yidaFieldOptionsFor = (current: string) => {
    if (current && !formFields.some((item) => item.field === current)) {
      return [{ value: current, label: current }, ...yidaFieldSelectOptions];
    }
    return yidaFieldSelectOptions;
  };
  const alertPathOptionsFor = (current: string) => {
    if (current && !alertPathOptions.includes(current)) {
      return [{ value: current, label: current }, ...alertPathSelectOptions];
    }
    return alertPathSelectOptions;
  };
  const fieldChoices = Array.from(
    new Map(fields.filter((field) => field.field.trim()).map((field) => [field.field.trim(), field])).entries(),
  );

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

  return (
    <>
      <Modal
        open
        onClose={onClose}
        title={title}
        size="xl"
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
                {alertPathOptions.length > 0 && (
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

          <datalist id="ab-alert-paths">
            {alertPathOptions.map((path) => (
              <option key={path} value={path} />
            ))}
          </datalist>
          <datalist id="ab-yida-form-fields">
            {formFields.map((field) => (
              <option key={field.field} value={field.field}>{field.label}</option>
            ))}
          </datalist>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('目标', 'Target')}
            </h4>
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
                  <p role="alert" className="mt-1 text-[11px] text-amber-300">{formFieldsError}</p>
                )}
                {!formFieldsError && formFieldsLoadedFor && formFieldsLoadedFor === formUUID.trim() && (
                  <p className="mt-1 text-[11px] text-text-muted">
                    {tr(`已加载 ${formFields.length} 个表单字段`, `Loaded ${formFields.length} form fields`)}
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
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
                {tr('字段映射', 'Field mappings')}
              </h4>
              <div className="flex flex-wrap items-center gap-2">
                {yidaFieldSelectOptions.length > 0 && (
                  <Select
                    aria-label={tr('选择宜搭表单字段', 'Select Yida form field')}
                    value=""
                    onValueChange={(value) => {
                      if (value) addYidaField(value);
                    }}
                    options={yidaFieldSelectOptions}
                    placeholder={tr('选择宜搭表单字段', 'Select Yida form field')}
                    searchable
                    className="w-64"
                  />
                )}
                {alertPathOptions.length > 0 && (
                  <Select
                    aria-label={tr('从样例载荷选择字段路径', 'Pick alert path from sample')}
                    value=""
                    onValueChange={(value) => {
                      if (value) addAlertPathField(value);
                    }}
                    options={alertPathSelectOptions}
                    placeholder={tr('从样例载荷选择字段路径', 'Pick alert path from sample')}
                    searchable
                    className="w-64"
                  />
                )}
                <Button variant="outline" size="sm" type="button" onClick={() => setFields([...fields, emptyFieldRow()])}>
                  <Plus size={12} />
                  {tr('新增字段', 'Add field')}
                </Button>
              </div>
            </div>
            <div className="og-resource-table" data-variant="quiet">
              <table className="w-full text-xs">
                <thead>
                  <tr>
                    <th>{tr('字段', 'Field')}</th>
                    <th>{tr('标签', 'Labels')}</th>
                    <th>{tr('类型', 'Type')}</th>
                    <th>{tr('取值来源', 'Source')}</th>
                    <th>{tr('默认 / 必填', 'Default / required')}</th>
                    <th className="text-right">{tr('操作', 'Actions')}</th>
                  </tr>
                </thead>
                <tbody>
                  {fields.map((field, index) => {
                    const isTimestamp = field.type === 'timestamp';
                    const isNow = isTimestamp && field.action === 'now';
                    const isOffset = isTimestamp && field.action === 'offset_now';
                    return (
                      <tr key={index}>
                        <td className="align-top">
                          {yidaFieldSelectOptions.length > 0 && (
                            <Select
                              aria-label={tr(`选择宜搭字段 ${index + 1}`, `Pick Yida field ${index + 1}`)}
                              value={field.field}
                              onValueChange={(value) => applyYidaFieldToRow(index, value)}
                              options={yidaFieldOptionsFor(field.field)}
                              placeholder={tr('选择宜搭字段', 'Select Yida field')}
                              searchable
                              className="mb-1 w-full"
                            />
                          )}
                          <Input
                            aria-label={tr(`字段 ID ${index + 1}`, `Field ID ${index + 1}`)}
                            value={field.field}
                            list="ab-yida-form-fields"
                            onChange={(e) => {
                              const value = e.target.value;
                              const match = formFields.find((item) => item.field === value);
                              if (match && value !== field.field) {
                                updateField(index, {
                                  field: value,
                                  label: match.label || value,
                                  label_en: match.label || value,
                                  type: match.type || 'text',
                                });
                              } else {
                                updateField(index, { field: value });
                              }
                            }}
                            placeholder="textField_xxx"
                            className="font-mono"
                          />
                        </td>
                        <td className="align-top">
                          <div className="space-y-1">
                            <Input
                              aria-label={tr(`中文标签 ${index + 1}`, `Chinese label ${index + 1}`)}
                              value={field.label}
                              onChange={(e) => updateField(index, { label: e.target.value })}
                              placeholder="告警标题"
                            />
                            <Input
                              aria-label={tr(`英文标签 ${index + 1}`, `English label ${index + 1}`)}
                              value={field.label_en}
                              onChange={(e) => updateField(index, { label_en: e.target.value })}
                              placeholder="Alert title"
                            />
                          </div>
                        </td>
                        <td className="align-top">
                          <Select
                            aria-label={tr(`字段类型 ${index + 1}`, `Field type ${index + 1}`)}
                            value={field.type}
                            onValueChange={(value) =>
                              updateField(index, {
                                type: value,
                                action: value === 'timestamp' ? field.action : '',
                                template: value === 'rich_text' ? field.template : '',
                              })
                            }
                            options={typeOptions}
                            className="w-32"
                          />
                        </td>
                        <td className="align-top">
                          <div className="space-y-1">
                            {isTimestamp && (
                              <Select
                                aria-label={tr(`时间动作 ${index + 1}`, `Timestamp action ${index + 1}`)}
                                value={field.action}
                                onValueChange={(value) => updateField(index, { action: value })}
                                options={timestampActionOptions}
                                className="w-full"
                              />
                            )}
                            {!isNow && alertPathOptions.length > 0 && (
                              <Select
                                aria-label={tr(`选择告警字段路径 ${index + 1}`, `Pick alert field path ${index + 1}`)}
                                value={field.path}
                                onValueChange={(value) => updateField(index, { path: value })}
                                options={alertPathOptionsFor(field.path)}
                                placeholder={tr('选择告警字段', 'Select alert field')}
                                searchable
                                className="w-full"
                              />
                            )}
                            {!isNow && (
                              <Input
                                aria-label={tr(`路径 ${index + 1}`, `Path ${index + 1}`)}
                                value={field.path}
                                list="ab-alert-paths"
                                onChange={(e) => updateField(index, { path: e.target.value })}
                                placeholder={field.pathList ? 'fingerprint, startsAt' : 'annotations.title'}
                                className="font-mono"
                              />
                            )}
                            {field.type === 'uuid' && (
                              <label className="flex items-center gap-1.5 text-[11px] text-text-muted">
                                <Checkbox
                                  aria-label={tr(`路径列表 ${index + 1}`, `Path list ${index + 1}`)}
                                  checked={field.pathList}
                                  onCheckedChange={(checked) => updateField(index, { pathList: checked })}
                                />
                                {tr('路径列表', 'Path list')}
                              </label>
                            )}
                            {!isNow && !isOffset && (
                              <>
                                <Input
                                  aria-label={tr(`常量值 ${index + 1}`, `Constant value ${index + 1}`)}
                                  value={field.value}
                                  onChange={(e) => updateField(index, { value: e.target.value })}
                                  placeholder={tr('JSON 常量值（与路径互斥）', 'Constant value as JSON (exclusive with path)')}
                                  className="font-mono"
                                />
                                <Input
                                  aria-label={tr(`值模板 ${index + 1}`, `Value template ${index + 1}`)}
                                  value={field.value_template}
                                  onChange={(e) => updateField(index, { value_template: e.target.value })}
                                  placeholder="{{ alert | labels_annotations_kv }}"
                                  className="font-mono"
                                />
                              </>
                            )}
                            {field.type === 'rich_text' && (
                              <Select
                                aria-label={tr(`富文本模板 ${index + 1}`, `Rich text template ${index + 1}`)}
                                value={field.template}
                                onValueChange={(value) => updateField(index, { template: value })}
                                options={fieldTemplateOptions}
                                className="w-full"
                              />
                            )}
                          </div>
                        </td>
                        <td className="align-top">
                          <div className="space-y-1">
                            <Input
                              aria-label={tr(`默认值 ${index + 1}`, `Default ${index + 1}`)}
                              value={field.default}
                              onChange={(e) => updateField(index, { default: e.target.value })}
                              placeholder={tr('JSON 值，如 "No Summary Provided"', 'JSON value, e.g. "No Summary Provided"')}
                              className="font-mono"
                            />
                            <label className="flex items-center gap-1.5 text-[11px] text-text-muted">
                              <Checkbox
                                aria-label={tr(`必填 ${index + 1}`, `Required ${index + 1}`)}
                                checked={field.required}
                                onCheckedChange={(checked) => updateField(index, { required: checked })}
                              />
                              {tr('必填', 'Required')}
                            </label>
                          </div>
                        </td>
                        <td className="align-top text-right">
                          <div className="flex flex-col items-end gap-1">
                            <div className="flex gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                type="button"
                                aria-label={tr('上移字段', 'Move field up')}
                                disabled={index === 0}
                                onClick={() => moveField(index, -1)}
                              >
                                <ArrowUp size={12} />
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                type="button"
                                aria-label={tr('下移字段', 'Move field down')}
                                disabled={index === fields.length - 1}
                                onClick={() => moveField(index, 1)}
                              >
                                <ArrowDown size={12} />
                              </Button>
                              <Button
                                variant="dangerGhost"
                                size="sm"
                                type="button"
                                aria-label={tr('删除字段', 'Remove field')}
                                onClick={() => setFields((prev) => prev.filter((_, i) => i !== index))}
                              >
                                <Trash2 size={12} />
                              </Button>
                            </div>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('事件', 'Events')}
            </h4>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <Label>{tr('触发事件动作', 'Fired action')}</Label>
                <Select
                  aria-label={tr('触发事件动作', 'Fired action')}
                  value={firedAction}
                  onValueChange={setFiredAction}
                  options={eventActionOptions}
                  className="w-full"
                />
              </div>
              <div>
                <Label htmlFor="ab-fired-fields">{tr('触发事件字段（逗号分隔）', 'Fired fields (comma separated)')}</Label>
                <Input
                  id="ab-fired-fields"
                  value={firedFields}
                  onChange={(e) => setFiredFields(e.target.value)}
                  placeholder={tr('留空=全部字段', 'Blank = all fields')}
                  className="font-mono"
                />
              </div>
              <div>
                <Label>{tr('恢复事件动作', 'Resolved action')}</Label>
                <Select
                  aria-label={tr('恢复事件动作', 'Resolved action')}
                  value={resolvedAction}
                  onValueChange={setResolvedAction}
                  options={eventActionOptions}
                  className="w-full"
                />
              </div>
              <div>
                <Label htmlFor="ab-resolved-fields">{tr('恢复事件字段（逗号分隔）', 'Resolved fields (comma separated)')}</Label>
                <Input
                  id="ab-resolved-fields"
                  value={resolvedFields}
                  onChange={(e) => setResolvedFields(e.target.value)}
                  placeholder={tr('留空=全部字段', 'Blank = all fields')}
                  className="font-mono"
                />
              </div>
            </div>
          </section>

          <section className="space-y-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('展示列', 'Display columns')}
            </h4>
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
          </section>

          <section className="space-y-2">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-muted">
              {tr('预览', 'Preview')}
            </h4>
            <p className="text-[11px] text-text-muted">
              {tr(
                '粘贴 Alertmanager webhook JSON 样例，调用 Morse 预览当前草稿的映射结果（不落库）。',
                'Paste an Alertmanager webhook JSON sample to preview the current draft through Morse (nothing is stored).',
              )}
            </p>
            <AlertBindingPreview
              definition={buildDefinition()}
              payloadText={samplePayloadText}
              onPayloadChange={setSamplePayloadText}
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
