import { afterEach, describe, expect, it } from 'vitest';

import type { CIType } from '../api/citype';
import { DEFAULT_LAYERS, setLayerDefinitions } from './ci-layers';
import { layerModels } from './model-layers';

function model(id: number, name: string, layer?: string, order = id): CIType {
  return {
    id,
    name,
    alias: name,
    enabled: true,
    is_attached: true,
    icon: '',
    order,
    unique_key: 'key',
    parent_ids: [],
    layer,
  };
}

const tr = (zh: string) => zh;

afterEach(() => setLayerDefinitions(DEFAULT_LAYERS));

describe('layerModels', () => {
  it('groups models by configured layer order, unclassified last, and sorts rows by order', () => {
    const sections = layerModels(
      [
        model(1, 'unlayered'),
        model(2, 'network', 'L7'),
        model(3, 'compute-b', 'L6', 20),
        model(4, 'compute-a', 'L6', 10),
        model(5, 'empty-layer', ''),
      ],
      tr,
    );

    expect(sections.map((section) => section.name)).toEqual(['计算与平台', '网络、存储与物理设施', '未分层']);
    expect(sections.map((section) => section.layer)).toEqual(['L6', 'L7', 'U']);
    expect(sections[0].rows.map((row) => row.name)).toEqual(['compute-a', 'compute-b']);
    expect(sections[2].rows.map((row) => row.name)).toEqual(['unlayered', 'empty-layer']);
  });

  it('uses configured layer names and ordering for custom layers', () => {
    setLayerDefinitions([
      { code: 'B', name: '二层', name_en: 'Second', color: '#112233', dark_color: '#AABBCC', order: 20 },
      { code: 'A', name: '一层', name_en: 'First', color: '#445566', dark_color: '', order: 10 },
    ]);
    const sections = layerModels([model(1, 'beta', 'B'), model(2, 'alpha', 'A')], tr);
    expect(sections.map((section) => section.name)).toEqual(['一层', '二层']);
    expect(sections.map((section) => section.key)).toEqual(['layer:A', 'layer:B']);
  });

  it('returns no sections for an empty model list', () => {
    expect(layerModels([], tr)).toEqual([]);
  });
});
