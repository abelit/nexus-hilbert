import { tr } from '@/i18n/locale';
import type { AlertBindingDefinition } from '@/api/alertBindings';
import type { DisplayColumn, FederationKind } from '@/api/federation';

const MAX_DISPLAY_COLUMNS = 64;
const COLUMN_KEY_RE = /^[a-z][a-z0-9_-]*$/;
const RENDER_MODES = new Set(['text', 'time', 'badge', 'link']);

/**
 * Dependency-free SHA-1 returning lowercase hex. Used for deterministic
 * collision-resistant suffixes on derived alert display-column keys; the Web
 * Crypto API is async and not available in every test runtime.
 */
export function sha1Hex(input: string): string {
  const bytes = new TextEncoder().encode(input);
  const bitLength = bytes.length * 8;
  const paddedLength = (((bytes.length + 8) >> 6) + 1) << 6;
  const buffer = new Uint8Array(paddedLength);
  buffer.set(bytes);
  buffer[bytes.length] = 0x80;
  const view = new DataView(buffer.buffer);
  view.setUint32(paddedLength - 8, Math.floor(bitLength / 0x100000000), false);
  view.setUint32(paddedLength - 4, bitLength >>> 0, false);

  let h0 = 0x67452301;
  let h1 = 0xefcdab89;
  let h2 = 0x98badcfe;
  let h3 = 0x10325476;
  let h4 = 0xc3d2e1f0;
  const w = new Uint32Array(80);

  for (let offset = 0; offset < paddedLength; offset += 64) {
    for (let i = 0; i < 16; i += 1) {
      w[i] = view.getUint32(offset + i * 4, false);
    }
    for (let i = 16; i < 80; i += 1) {
      const t = w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16];
      w[i] = ((t << 1) | (t >>> 31)) >>> 0;
    }

    let a = h0;
    let b = h1;
    let c = h2;
    let d = h3;
    let e = h4;
    for (let i = 0; i < 80; i += 1) {
      let f: number;
      let k: number;
      if (i < 20) {
        f = (b & c) | (~b & d);
        k = 0x5a827999;
      } else if (i < 40) {
        f = b ^ c ^ d;
        k = 0x6ed9eba1;
      } else if (i < 60) {
        f = (b & c) | (b & d) | (c & d);
        k = 0x8f1bbcdc;
      } else {
        f = b ^ c ^ d;
        k = 0xca62c1d6;
      }
      const temp = ((((a << 5) | (a >>> 27)) >>> 0) + (f >>> 0) + e + k + w[i]) >>> 0;
      e = d;
      d = c;
      c = ((b << 30) | (b >>> 2)) >>> 0;
      b = a;
      a = temp;
    }
    h0 = (h0 + a) >>> 0;
    h1 = (h1 + b) >>> 0;
    h2 = (h2 + c) >>> 0;
    h3 = (h3 + d) >>> 0;
    h4 = (h4 + e) >>> 0;
  }

  return [h0, h1, h2, h3, h4].map((value) => value.toString(16).padStart(8, '0')).join('');
}

export function sanitizeColumnKeyPart(input: string): string {
  return input.toLowerCase().replace(/[^a-z0-9_-]/g, '_');
}

/**
 * `alert_` + sanitized lowercase `<bindingKey>_<fieldId>` + 8-char
 * sha1(`<bindingKey>:<fieldId>`), bounded to 64 chars while keeping the hash.
 */
export function generateAlertColumnKey(bindingKey: string, field: string): string {
  const hash = sha1Hex(`${bindingKey}:${field}`).slice(0, 8);
  const base = `alert_${sanitizeColumnKeyPart(`${bindingKey}_${field}`)}`;
  const maxBase = MAX_DISPLAY_COLUMNS - hash.length;
  const bounded = base.length > maxBase ? base.slice(0, maxBase) : base;
  return `${bounded}${hash}`;
}

export function resolveAlertColumnKind(definition: AlertBindingDefinition | null | undefined): FederationKind {
  return definition?.display?.federation_kind === 'itsm_ticket' ? 'itsm_ticket' : 'external_alert';
}

export function defaultAlertColumnPathPrefix(bindingKey: string, kind: FederationKind): string {
  if (kind === 'itsm_ticket') return 'form_data.data';
  if (bindingKey === 'default') return 'notify_data.yida_flow.data';
  return `notify_data.yida_flow_bindings.${bindingKey}.data`;
}

export type AlertColumnSyncResult =
  | { ok: true; kind: FederationKind; columns: DisplayColumn[] }
  | { ok: false; error: string };

type PlanInput =
  | { key: string; definition?: AlertBindingDefinition | null }
  | { key: string; draft?: AlertBindingDefinition | null; definition?: AlertBindingDefinition | null };

/**
 * Builds the merged federation display-column list for a binding. Existing
 * non-`alert_` columns are kept untouched; stale `alert_` columns are dropped;
 * new columns come only from `display.columns`. Over-limit merges fail with
 * an explicit list of excess columns instead of silently truncating.
 */
export function planAlertColumnSync(input: PlanInput, existing: DisplayColumn[]): AlertColumnSyncResult {
  const definition = 'draft' in input && input.draft && Object.keys(input.draft).length > 0
    ? input.draft
    : input.definition ?? null;
  if (!definition) {
    return { ok: false, error: tr('未找到告警表单定义，请先保存草稿。', 'Binding definition not found; save a draft first.') };
  }

  const kind = resolveAlertColumnKind(definition);
  const display = definition.display ?? {};
  const displayColumns = display.columns ?? [];
  if (displayColumns.length === 0) {
    return {
      ok: false,
      error: tr(
        'display.columns 为空，请先在编辑器中勾选要派生的展示列。',
        'display.columns is empty; select columns to derive in the editor first.',
      ),
    };
  }

  const fieldDefs = new Map((definition.fields ?? []).map((field) => [field.field, field]));
  const kept = existing
    .filter((column) => !column.key.startsWith('alert_'))
    .map((column) => ({ ...column }));
  const usedKeys = new Set(kept.map((column) => column.key));
  const prefix = display.path_prefix?.trim() || defaultAlertColumnPathPrefix(input.key, kind);
  const generated: DisplayColumn[] = [];

  for (const [index, col] of displayColumns.entries()) {
    const fieldID = (col.field ?? '').trim();
    if (!fieldID) {
      return {
        ok: false,
        error: tr(
          `display.columns[${index}].field 不能为空。`,
          `display.columns[${index}].field must not be empty.`,
        ),
      };
    }

    const fieldDef = fieldDefs.get(fieldID);
    const explicitKey = (col.column_key ?? '').trim();
    const key = explicitKey || generateAlertColumnKey(input.key, fieldID);
    if (!COLUMN_KEY_RE.test(key) || key.length > MAX_DISPLAY_COLUMNS) {
      return {
        ok: false,
        error: tr(
          `display.columns[${index}].column_key「${key}」不合法：须匹配 ^[a-z][a-z0-9_-]*$ 且不超过 64 字符。`,
          `display.columns[${index}].column_key "${key}" is invalid: must match ^[a-z][a-z0-9_-]*$ and be at most 64 characters.`,
        ),
      };
    }
    if (!key.startsWith('alert_')) {
      return {
        ok: false,
        error: tr(
          `display.columns[${index}].column_key「${key}」必须以 alert_ 开头，同步只管理 alert_ 列。`,
          `display.columns[${index}].column_key "${key}" must start with alert_; sync only manages alert_ columns.`,
        ),
      };
    }
    if (usedKeys.has(key)) {
      return {
        ok: false,
        error: tr(
          `display.columns[${index}].column_key「${key}」重复。`,
          `display.columns[${index}].column_key "${key}" is duplicated.`,
        ),
      };
    }
    usedKeys.add(key);

    const render = (col.render ?? '').trim() || (fieldDef?.type === 'timestamp' ? 'time' : 'text');
    if (!RENDER_MODES.has(render)) {
      return {
        ok: false,
        error: tr(
          `display.columns[${index}].render「${render}」不合法。`,
          `display.columns[${index}].render "${render}" is invalid.`,
        ),
      };
    }

    const labelZh = (col.label_zh ?? '').trim() || (fieldDef?.label ?? '').trim();
    const labelEn = (col.label_en ?? '').trim() || (fieldDef?.label_en ?? '').trim();
    generated.push({
      key,
      kind: 'custom',
      path: `${prefix}.${fieldID}`,
      render: render as DisplayColumn['render'],
      label_zh: labelZh,
      label_en: labelEn || (labelZh ? '' : fieldID),
      visible: true,
      position: 0,
    });
  }

  const merged = [...kept, ...generated].map((column, position) => ({ ...column, position }));
  if (merged.length > MAX_DISPLAY_COLUMNS) {
    const excess = merged.slice(MAX_DISPLAY_COLUMNS).map((column) => column.key);
    return {
      ok: false,
      error: tr(
        `展示列合并后共 ${merged.length} 列，超过上限 ${MAX_DISPLAY_COLUMNS} 列。超出列：${excess.join('、')}。请先删除多余列后重试。`,
        `Merged display columns total ${merged.length}, exceeding the ${MAX_DISPLAY_COLUMNS}-column limit. Excess columns: ${excess.join(', ')}. Remove extra columns and retry.`,
      ),
    };
  }
  return { ok: true, kind, columns: merged };
}
