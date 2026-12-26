// Architectural layers used by the unified AIOps atlas.
//
// The model's layer is configured through the model configuration API
// (CI type `layer`) and travels with CI type, search and lineage payloads.
// This module only owns presentation labels, ordering and the colour token
// mapping; it never carries a model-to-layer table of its own.

export type LayerKey = 'L1' | 'L2' | 'L3' | 'L4' | 'L5' | 'L6' | 'L7' | 'G' | 'O' | 'X' | 'U';

export const LAYER_ORDER: readonly LayerKey[] = ['L1', 'L2', 'L3', 'L4', 'L5', 'L6', 'L7', 'G', 'O', 'X', 'U'];

/** Layers an operator may assign in the model configuration form. */
export const CONFIGURABLE_LAYERS: readonly Exclude<LayerKey, 'U'>[] = [
  'L1', 'L2', 'L3', 'L4', 'L5', 'L6', 'L7', 'G', 'O', 'X',
];

const LAYER_TEXT: Record<LayerKey, { zh: string; en: string }> = {
  L1: { zh: '业务与产品', en: 'Business & products' },
  L2: { zh: '应用与逻辑服务', en: 'Applications & logical services' },
  L3: { zh: '访问入口与路由', en: 'Access & routing' },
  L4: { zh: '部署与运行实例', en: 'Deployment & runtime instances' },
  L5: { zh: '数据与中间件', en: 'Data & middleware' },
  L6: { zh: '计算与平台', en: 'Compute & platform' },
  L7: { zh: '网络、存储与物理设施', en: 'Network, storage & facilities' },
  G: { zh: '组织与责任', en: 'Organization & ownership' },
  O: { zh: '可观测性与目标', en: 'Observability & objectives' },
  X: { zh: '模板与复核区', en: 'Templates & review' },
  U: { zh: '未分层', en: 'Unclassified' },
};

/** Translate a layer key for use in labels, titles and accessible names. */
export function layerLabel(layer: LayerKey, tr: (zh: string, en: string) => string): string {
  const text = LAYER_TEXT[layer];
  return tr(text.zh, text.en);
}

/** Normalize a backend layer value; unknown or empty values become U. */
export function normalizeLayer(raw?: string | null): LayerKey {
  const value = (raw ?? '').trim().toUpperCase();
  if (!value) return 'U';
  return (LAYER_ORDER as readonly string[]).includes(value) ? (value as LayerKey) : 'U';
}

/** Present layers in atlas reading order; deduplicates and drops empty keys. */
export function sortLayerKeys(keys: Iterable<LayerKey>): LayerKey[] {
  const present = new Set(keys);
  return LAYER_ORDER.filter((key) => present.has(key));
}

/** CSS custom property carrying this layer's light/dark colour. */
export function layerColorVar(layer: LayerKey): string {
  return `var(--cmdb-layer-${layer.toLowerCase()})`;
}
