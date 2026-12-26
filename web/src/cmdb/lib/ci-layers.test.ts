import { describe, expect, it } from 'vitest';

import {
  CONFIGURABLE_LAYERS,
  LAYER_ORDER,
  layerColorVar,
  layerLabel,
  normalizeLayer,
  sortLayerKeys,
  type LayerKey,
} from './ci-layers';

describe('architectural layers', () => {
  it('normalizes backend layer values and treats empty or unknown as unclassified', () => {
    expect(normalizeLayer('L1')).toBe('L1');
    expect(normalizeLayer(' l4 ')).toBe('L4');
    expect(normalizeLayer('G')).toBe('G');
    expect(normalizeLayer('')).toBe('U');
    expect(normalizeLayer(undefined)).toBe('U');
    expect(normalizeLayer('custom')).toBe('U');
    expect(normalizeLayer('U')).toBe('U');
  });

  it('exposes the atlas layer labels in both languages', () => {
    expect(layerLabel('L1', (zh) => zh)).toBe('业务与产品');
    expect(layerLabel('L7', (_, en) => en)).toBe('Network, storage & facilities');
    expect(layerLabel('U', (zh) => zh)).toBe('未分层');
    expect(CONFIGURABLE_LAYERS).toEqual(['L1', 'L2', 'L3', 'L4', 'L5', 'L6', 'L7', 'G', 'O', 'X']);
  });

  it('orders only the layers present and puts unclassified last', () => {
    const present: LayerKey[] = ['L7', 'U', 'L1', 'G', 'L4', 'L1'];
    expect(sortLayerKeys(present)).toEqual(['L1', 'L4', 'L7', 'G', 'U']);
    expect(LAYER_ORDER[LAYER_ORDER.length - 1]).toBe('U');
  });

  it('exposes a CSS custom property per layer for the graph palette', () => {
    expect(layerColorVar('L1')).toBe('var(--cmdb-layer-l1)');
    expect(layerColorVar('U')).toBe('var(--cmdb-layer-u)');
  });
});
