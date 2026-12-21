import { describe, expect, it } from 'vitest';

import type { AlertBindingField } from '@/api/alertBindings';
import {
  applyFieldType,
  applySourceKind,
  buildBindingField,
  deriveSourceKind,
  emptyFieldRow,
  fieldRowFrom,
  parsePreviewFormData,
  previewErrorsForField,
} from './alertMappingModel';

describe('alert mapping model', () => {
  it('derives source kinds from existing definition keys', () => {
    expect(deriveSourceKind({ type: 'timestamp', action: 'now' })).toBe('now');
    expect(deriveSourceKind({ type: 'timestamp', action: 'offset_now', path: 'labels.sla' })).toBe('offset_now');
    expect(deriveSourceKind({ type: 'text', value_template: '{{ status }}' })).toBe('template');
    expect(deriveSourceKind({ type: 'number', value: 0 })).toBe('constant');
    expect(deriveSourceKind({ type: 'text', path: 'annotations.title' })).toBe('alert_path');
    expect(deriveSourceKind({ type: 'rich_text', template: 'alert_detail_dark_v2.html.j2' })).toBe(
      'rich_text_template',
    );
    expect(deriveSourceKind({ type: 'rich_text', path: 'annotations.details', template: 'tpl' })).toBe(
      'alert_path',
    );
  });

  it('round-trips existing field variants without changing values', () => {
    const fields: AlertBindingField[] = [
      {
        field: 'textField_title',
        label: '告警标题',
        label_en: 'Alert title',
        type: 'text',
        path: 'annotations.title',
        default: 'No Summary Provided',
      },
      {
        field: 'editorField_detail',
        label: '告警详情',
        type: 'rich_text',
        path: 'annotations.details',
        template: 'alert_detail_dark_v2.html.j2',
      },
      {
        field: 'textField_kv',
        label: '告警加工信息',
        type: 'text',
        value_template: '{{ alert | labels_annotations_kv }}',
      },
      { field: 'textField_raw', type: 'json', path: '.' },
      { field: 'textField_id', type: 'uuid', path: ['fingerprint', 'startsAt'] },
      { field: 'dateField_start', type: 'timestamp', path: 'startsAt' },
      {
        field: 'dateField_sla',
        type: 'timestamp',
        action: 'offset_now',
        path: 'labels.cmdb_service_sla_response_time',
      },
      { field: 'dateField_now', type: 'timestamp', action: 'now' },
      { field: 'employeeField_owner', type: 'employee', path: 'labels.owner', default: '' },
      { field: 'numberField_priority', type: 'number', value: 0, default: 42 },
      { field: 'textField_flag', type: 'text', value: true, default: false },
      { field: 'editorField_tpl', type: 'rich_text', template: 'alert_detail_dark_v2.html.j2' },
    ];

    for (const field of fields) {
      expect(buildBindingField(fieldRowFrom(field))).toEqual(field);
    }
  });

  it('switches source kinds and clears conflicting source keys', () => {
    const withPath = { ...emptyFieldRow(), field: 'textField_a', type: 'text', path: 'labels.host' };
    const constant = applySourceKind(withPath, 'constant');
    expect(constant).toMatchObject({
      sourceKind: 'constant',
      path: '',
      value_template: '',
      action: '',
    });
    const now = applySourceKind(withPath, 'now');
    expect(now).toMatchObject({
      sourceKind: 'now',
      type: 'timestamp',
      action: 'now',
      path: '',
    });
    const offset = applySourceKind({ ...withPath, sourceKind: 'offset_now' }, 'offset_now');
    expect(offset).toMatchObject({ type: 'timestamp', action: 'offset_now', path: 'labels.host' });
    const richTemplate = applySourceKind(
      { ...emptyFieldRow(), type: 'rich_text', template: 'tpl' },
      'rich_text_template',
    );
    expect(richTemplate).toMatchObject({
      type: 'rich_text',
      sourceKind: 'rich_text_template',
      path: '',
      template: 'tpl',
    });
  });

  it('resets incompatible source kinds when the target type changes', () => {
    const nowField = applySourceKind({ ...emptyFieldRow(), field: 'dateField_a' }, 'now');
    const asText = applyFieldType(nowField, 'text');
    expect(asText).toMatchObject({ type: 'text', sourceKind: 'alert_path', action: '' });

    const richTpl = applySourceKind(
      { ...emptyFieldRow(), field: 'editorField_a', type: 'rich_text', template: 'tpl' },
      'rich_text_template',
    );
    const asJson = applyFieldType(richTpl, 'json');
    expect(asJson).toMatchObject({ type: 'json', sourceKind: 'alert_path', template: '' });

    const pathField = { ...emptyFieldRow(), field: 'dateField_b', type: 'timestamp', path: 'startsAt' };
    const stillTimestamp = applyFieldType(pathField, 'timestamp');
    expect(stillTimestamp).toMatchObject({ type: 'timestamp', sourceKind: 'alert_path', path: 'startsAt' });
  });

  it('parses preview form data and filters field-specific errors', () => {
    expect(parsePreviewFormData('{"textField_a":"ok"}')).toEqual({ textField_a: 'ok' });
    expect(parsePreviewFormData({ textField_a: 'ok' })).toEqual({ textField_a: 'ok' });
    expect(parsePreviewFormData('')).toBeNull();
    expect(parsePreviewFormData('not-json')).toBeNull();
    expect(parsePreviewFormData([])).toBeNull();

    const errors = [
      { field: 'textField_a', reason: 'required value missing' },
      { field: 'fields[1].type', reason: 'unknown type "bogus"' },
      'global warning',
    ];
    expect(previewErrorsForField(errors, 'textField_a', 0)).toEqual(['required value missing']);
    expect(previewErrorsForField(errors, 'textField_b', 1)).toEqual(['unknown type "bogus"']);
    expect(previewErrorsForField(errors, 'textField_c', 2)).toEqual([]);
  });
});
