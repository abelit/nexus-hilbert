import { describe, expect, it } from 'vitest';

import type { TypeAttribute } from '../api/citype';
import { instanceDisplayLabel } from './instance-label';

const attribute = (name: string): TypeAttribute => ({
  id: 1,
  name,
  alias: name,
  value_type: '2',
  is_choice: false,
  is_list: false,
  is_unique: false,
  is_index: true,
  is_link: false,
  is_password: false,
  is_sortable: false,
  is_dynamic: false,
  is_bool: false,
  is_file: false,
  is_reference: false,
  is_computed: false,
  has_compute_script: false,
  has_choice_web_hook: false,
  has_choice_other: false,
  is_indexed: true,
  storage_table: 'c_value_index_texts',
  is_required: false,
  order: 1,
  default_show: true,
  inherited: false,
});

describe('instance display labels', () => {
  it('uses the configured display attribute before name and the identifying attribute', () => {
    const values = { uuid: '896fcdc1', name: '零售产品线', title: '产品线标题' };
    expect(
      instanceDisplayLabel(values, { showName: 'title', uniqueKey: 'uuid', attributes: [], id: 7 }),
    ).toBe('产品线标题');
  });

  it('falls through empty display values to name, alias, then the unique key', () => {
    const input = { showName: 'title', uniqueKey: 'uuid', attributes: [attribute('title'), attribute('uuid')], id: 7 };
    expect(instanceDisplayLabel({ title: '', name: '零售产品线', alias: '零售', uuid: '896fcdc1' }, input)).toBe('零售产品线');
    expect(instanceDisplayLabel({ title: '', name: '', alias: '零售', uuid: '896fcdc1' }, input)).toBe('零售');
    expect(instanceDisplayLabel({ title: '', name: '', alias: '', uuid: '896fcdc1' }, input)).toBe('896fcdc1');
  });

  it('uses the model attributes in order before the instance id', () => {
    const input = { uniqueKey: 'uuid', attributes: [attribute('uuid'), attribute('code'), attribute('owner')], id: 7 };
    expect(instanceDisplayLabel({ uuid: '', code: 'PL-01', owner: 'ops' }, input)).toBe('PL-01');
    expect(instanceDisplayLabel({ uuid: '' }, input)).toBe('#7');
  });

  it('does not mistake the unique-key fallback for a configured display attribute', () => {
    // A model without show_name: both the root and a neighbour must prefer name.
    const input = { showName: undefined, uniqueKey: 'uuid', attributes: [], id: 7 };
    expect(instanceDisplayLabel({ uuid: '896fcdc1', name: '零售产品线' }, input)).toBe('零售产品线');
  });
});
