import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { describe, expect, it } from 'vitest';

import {
  LAYER_ORDER,
  MODEL_LAYER,
  layerColorVar,
  layerLabel,
  modelLayer,
  sortLayerKeys,
  type LayerKey,
} from './ci-layers';

type Dictionary = {
  layers: Record<string, string>;
  models: Record<string, { layer: string }>;
};

const dictionaryPath = [
  resolve(process.cwd(), '../docs/design/CMDB-AIOps-Design/model-relations-current.json'),
  resolve(process.cwd(), 'docs/design/CMDB-AIOps-Design/model-relations-current.json'),
].find((candidate) => existsSync(candidate));
if (!dictionaryPath) throw new Error('design dictionary not found');
const dictionary = JSON.parse(readFileSync(dictionaryPath, 'utf8')) as Dictionary;

describe('architectural layers', () => {
  it('keeps the model-to-layer map and layer names in sync with the design dictionary', () => {
    expect(Object.keys(MODEL_LAYER).sort()).toEqual(Object.keys(dictionary.models).sort());
    for (const [name, model] of Object.entries(dictionary.models)) {
      expect(MODEL_LAYER[name]).toBe(model.layer);
    }
    const tr = (zh: string) => zh;
    for (const [key, label] of Object.entries(dictionary.layers)) {
      expect(layerLabel(key as LayerKey, tr)).toBe(label);
    }
  });

  it('reads the layer of a model name and falls back to U for unknown models', () => {
    expect(modelLayer('biz')).toBe('L1');
    expect(modelLayer('service_instance')).toBe('L4');
    expect(modelLayer('host')).toBe('L6');
    expect(modelLayer('server|host')).toBe('L6');
    expect(modelLayer('a_field_custom_model')).toBe('U');
    expect(modelLayer(undefined)).toBe('U');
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
