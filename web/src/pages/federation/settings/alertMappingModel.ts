import type { AlertBindingField } from '@/api/alertBindings';

// How a target form field gets its value. Derived from the existing definition
// keys so the wire protocol stays unchanged.
export type FieldSourceKind =
  | 'alert_path'
  | 'constant'
  | 'template'
  | 'now'
  | 'offset_now'
  | 'rich_text_template';

export type FieldRow = {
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
  sourceKind: FieldSourceKind;
  // UI-only expansion/manual-entry flags. They are never serialized.
  advancedOpen: boolean;
  pathManual: boolean;
  targetManual: boolean;
};

export function emptyFieldRow(): FieldRow {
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
    sourceKind: 'alert_path',
    advancedOpen: false,
    pathManual: false,
    targetManual: false,
  };
}

// Field value/default are edited as raw JSON text so their JSON type and
// presence round-trip exactly (e.g. "" vs absent, 0 vs "0", false vs "false").
// Blank input means the key is unset.
export function jsonToFieldText(value: unknown): string {
  if (value === undefined) return '';
  const text = JSON.stringify(value);
  return text === undefined ? '' : text;
}

export function parseFieldText(text: string): unknown {
  const trimmed = text.trim();
  if (trimmed === '') return undefined;
  try {
    return JSON.parse(trimmed);
  } catch {
    // Fall back to a plain string so free-form typing stays usable.
    return text;
  }
}

export function splitList(text: string): string[] {
  return text
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

export function deriveSourceKind(
  field: Pick<AlertBindingField, 'type' | 'path' | 'value' | 'value_template' | 'action' | 'template'>,
): FieldSourceKind {
  if (field.type === 'timestamp' && field.action === 'now') return 'now';
  if (field.type === 'timestamp' && field.action === 'offset_now') return 'offset_now';
  if (field.value_template) return 'template';
  if (field.value !== undefined) return 'constant';
  if (field.path !== undefined) return 'alert_path';
  if (field.type === 'rich_text' && field.template) return 'rich_text_template';
  return 'alert_path';
}

export function fieldRowFrom(field: AlertBindingField): FieldRow {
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
    sourceKind: deriveSourceKind(field),
    advancedOpen: false,
    pathManual: false,
    targetManual: false,
  };
}

export function isBlankField(field: FieldRow): boolean {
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

export function sourceKindOptionsForType(type: string, current: FieldSourceKind): FieldSourceKind[] {
  let options: FieldSourceKind[];
  if (type === 'uuid') {
    options = ['alert_path'];
  } else if (type === 'timestamp') {
    options = ['alert_path', 'constant', 'template', 'now', 'offset_now'];
  } else if (type === 'rich_text') {
    options = ['alert_path', 'constant', 'template', 'rich_text_template'];
  } else {
    options = ['alert_path', 'constant', 'template'];
  }
  if (!options.includes(current)) return [...options, current];
  return options;
}

export function applySourceKind(field: FieldRow, kind: FieldSourceKind): FieldRow {
  const base: FieldRow = { ...field, sourceKind: kind };
  switch (kind) {
    case 'alert_path':
      return {
        ...base,
        action: '',
        value: '',
        value_template: '',
        pathList: field.type === 'uuid' ? field.pathList : false,
      };
    case 'constant':
      return { ...base, path: '', pathList: false, value_template: '', action: '' };
    case 'template':
      return { ...base, path: '', pathList: false, value: '', action: '' };
    case 'now':
      return {
        ...base,
        type: 'timestamp',
        path: '',
        pathList: false,
        value: '',
        value_template: '',
        action: 'now',
      };
    case 'offset_now':
      return {
        ...base,
        type: 'timestamp',
        pathList: false,
        value: '',
        value_template: '',
        action: 'offset_now',
      };
    case 'rich_text_template':
      return {
        ...base,
        type: 'rich_text',
        path: '',
        pathList: false,
        value: '',
        value_template: '',
        action: '',
      };
    default:
      return base;
  }
}

export function applyFieldType(field: FieldRow, type: string): FieldRow {
  const nextType = type || 'text';
  let sourceKind = field.sourceKind;
  let resetSource = false;
  if (nextType === 'uuid' && sourceKind !== 'alert_path') {
    sourceKind = 'alert_path';
    resetSource = true;
  }
  if (nextType !== 'timestamp' && (sourceKind === 'now' || sourceKind === 'offset_now')) {
    sourceKind = 'alert_path';
    resetSource = true;
  }
  if (nextType !== 'rich_text' && sourceKind === 'rich_text_template') {
    sourceKind = 'alert_path';
    resetSource = true;
  }
  const action =
    nextType === 'timestamp'
      ? sourceKind === 'now'
        ? 'now'
        : sourceKind === 'offset_now'
          ? 'offset_now'
          : ''
      : '';
  return {
    ...field,
    type: nextType,
    sourceKind,
    action,
    pathList: nextType === 'uuid' ? field.pathList : false,
    template: nextType === 'rich_text' ? field.template : '',
    ...(resetSource ? { value: '', value_template: '' } : {}),
  };
}

export function buildBindingField(field: FieldRow): AlertBindingField {
  const type = field.type || 'text';
  const out: AlertBindingField = { field: field.field.trim(), type };
  if (field.label.trim()) out.label = field.label.trim();
  if (field.label_en.trim()) out.label_en = field.label_en.trim();

  switch (field.sourceKind) {
    case 'alert_path':
      if (field.path.trim()) {
        out.path = type === 'uuid' && field.pathList ? splitList(field.path) : field.path.trim();
      }
      break;
    case 'offset_now':
      out.action = 'offset_now';
      if (field.path.trim()) out.path = field.path.trim();
      break;
    case 'now':
      out.action = 'now';
      break;
    case 'constant': {
      const value = parseFieldText(field.value);
      if (value !== undefined) out.value = value;
      break;
    }
    case 'template':
      if (field.value_template.trim()) out.value_template = field.value_template;
      break;
    case 'rich_text_template':
      break;
  }

  const defaultValue = parseFieldText(field.default);
  if (defaultValue !== undefined) out.default = defaultValue;
  if (field.required) out.required = true;
  if (type === 'rich_text' && field.template.trim()) out.template = field.template.trim();
  return out;
}

export function parsePreviewFormData(raw: unknown): Record<string, unknown> | null {
  if (raw === null || raw === undefined || raw === '') return null;
  let parsed: unknown = raw;
  if (typeof raw === 'string') {
    try {
      parsed = JSON.parse(raw);
    } catch {
      return null;
    }
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  return parsed as Record<string, unknown>;
}

export function previewErrorsForField(
  errors: unknown,
  fieldID: string,
  definitionIndex: number | null,
): string[] {
  if (!Array.isArray(errors)) return [];
  const out: string[] = [];
  for (const entry of errors) {
    if (!entry || typeof entry !== 'object') continue;
    const obj = entry as { field?: unknown; reason?: unknown; message?: unknown };
    const field = typeof obj.field === 'string' ? obj.field : '';
    const reason =
      typeof obj.reason === 'string'
        ? obj.reason
        : typeof obj.message === 'string'
          ? obj.message
          : '';
    if (!reason) continue;
    if (fieldID && field === fieldID) {
      out.push(reason);
    } else if (
      definitionIndex !== null &&
      (field.startsWith(`fields[${definitionIndex}]`) || field === `fields[${definitionIndex}]`)
    ) {
      out.push(reason);
    }
  }
  return out;
}
