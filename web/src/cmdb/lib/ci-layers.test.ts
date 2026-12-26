import { afterEach, describe, expect, it } from 'vitest';

import {
  DEFAULT_LAYERS,
  LAYER_ORDER,
  getLayerDefinitions,
  layerColor,
  layerColorVar,
  layerDarkColor,
  layerLabel,
  normalizeLayer,
  setLayerDefinitions,
  sortLayerKeys,
  type LayerKey,
} from './ci-layers';

describe('architectural layers', () => {
  afterEach(() => {
    setLayerDefinitions(DEFAULT_LAYERS);
  });

  it('normalizes backend layer values and treats empty as unclassified', () => {
    expect(normalizeLayer('L1')).toBe('L1');
    expect(normalizeLayer(' l4 ')).toBe('L4');
    expect(normalizeLayer('G')).toBe('G');
    expect(normalizeLayer('custom')).toBe('CUSTOM');
    expect(normalizeLayer('')).toBe('U');
    expect(normalizeLayer(undefined)).toBe('U');
    expect(normalizeLayer('U')).toBe('U');
  });

  it('exposes the fallback layer labels in both languages', () => {
    expect(layerLabel('L1', (zh) => zh)).toBe('业务与产品');
    expect(layerLabel('L7', (_, en) => en)).toBe('Network, storage & facilities');
    expect(layerLabel('U', (zh) => zh)).toBe('未分层');
  });

  it('replaces the catalog from backend definitions and sorts by configured order', () => {
    setLayerDefinitions([
      { code: 'B', name: '第二层', name_en: 'Second', color: '#112233', dark_color: '#AABBCC', order: 20 },
      { code: 'A', name: '第一层', name_en: 'First', color: '#445566', dark_color: '', order: 10 },
    ]);
    expect(getLayerDefinitions().map((layer) => layer.code)).toEqual(['A', 'B']);
    expect(layerLabel('A', (_, en) => en)).toBe('First');
    expect(layerColor('B')).toBe('#112233');
    expect(layerDarkColor('B')).toBe('#AABBCC');
    expect(layerDarkColor('A')).toBe('#445566');
    expect(sortLayerKeys(['B', 'U', 'A', 'CUSTOM'])).toEqual(['A', 'B', 'CUSTOM', 'U']);
  });

  it('orders the default layers and puts unclassified last', () => {
    const present: LayerKey[] = ['L7', 'U', 'L1', 'G', 'L4', 'L1'];
    expect(sortLayerKeys(present)).toEqual(['L1', 'L4', 'L7', 'G', 'U']);
    expect(LAYER_ORDER[LAYER_ORDER.length - 1]).toBe('U');
  });

  it('exposes a CSS custom property per layer for the graph palette', () => {
    expect(layerColorVar('L1')).toBe('var(--cmdb-layer-l1)');
    expect(layerColorVar('U')).toBe('var(--cmdb-layer-u)');
  });
});
