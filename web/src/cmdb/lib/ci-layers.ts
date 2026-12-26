import { useSyncExternalStore } from 'react';

// Configurable architectural layers.
//
// Layer definitions (code, names, colours, order) are stored by the backend
// and maintained through /v1/cmdb/ci-type-layers. This module holds the live
// catalog fetched by the CMDB shell and offers presentation helpers. The
// built-in defaults below are only a pre-fetch/test fallback; once the API
// responds the server list replaces them completely.

export type LayerKey = string;

export type LayerDefinition = {
  code: string;
  name: string;
  name_en: string;
  color: string;
  dark_color: string;
  order: number;
};

export const UNCLASSIFIED_LAYER = 'U';

export const DEFAULT_LAYERS: readonly LayerDefinition[] = [
  { code: 'L1', name: '业务与产品', name_en: 'Business & products', color: '#2D6D8C', dark_color: '#73BCDC', order: 10 },
  { code: 'L2', name: '应用与逻辑服务', name_en: 'Applications & logical services', color: '#37795A', dark_color: '#77C7A1', order: 20 },
  { code: 'L3', name: '访问入口与路由', name_en: 'Access & routing', color: '#76599A', dark_color: '#B79BE6', order: 30 },
  { code: 'L4', name: '部署与运行实例', name_en: 'Deployment & runtime instances', color: '#A9542E', dark_color: '#EF9A72', order: 40 },
  { code: 'L5', name: '数据与中间件', name_en: 'Data & middleware', color: '#287A76', dark_color: '#67C6C0', order: 50 },
  { code: 'L6', name: '计算与平台', name_en: 'Compute & platform', color: '#576B8D', dark_color: '#97B0DC', order: 60 },
  { code: 'L7', name: '网络、存储与物理设施', name_en: 'Network, storage & facilities', color: '#78674B', dark_color: '#C9B488', order: 70 },
  { code: 'G', name: '组织与责任', name_en: 'Organization & ownership', color: '#874B69', dark_color: '#D190B1', order: 80 },
  { code: 'O', name: '可观测性与目标', name_en: 'Observability & objectives', color: '#874B69', dark_color: '#D190B1', order: 90 },
  { code: 'X', name: '模板与复核区', name_en: 'Templates & review', color: '#64748B', dark_color: '#94A3B8', order: 100 },
];

/** Fallback reading order used before the layer API responds and in tests. */
export const LAYER_ORDER: readonly LayerKey[] = [...DEFAULT_LAYERS.map((layer) => layer.code), UNCLASSIFIED_LAYER];

function normalizeDefinitions(definitions: ReadonlyArray<LayerDefinition>): LayerDefinition[] {
  const seen = new Set<string>();
  const out: LayerDefinition[] = [];
  for (const raw of definitions) {
    const code = String(raw.code ?? '').trim().toUpperCase();
    if (!code || code === UNCLASSIFIED_LAYER || seen.has(code)) continue;
    seen.add(code);
    out.push({
      code,
      name: String(raw.name ?? code),
      name_en: String(raw.name_en ?? ''),
      color: String(raw.color ?? '#64748B'),
      dark_color: String(raw.dark_color ?? ''),
      order: Number.isFinite(Number(raw.order)) ? Number(raw.order) : 0,
    });
  }
  return out.sort((left, right) => left.order - right.order || left.code.localeCompare(right.code));
}

let activeLayers: LayerDefinition[] = normalizeDefinitions(DEFAULT_LAYERS);
const listeners = new Set<() => void>();

export function setLayerDefinitions(definitions: ReadonlyArray<LayerDefinition>): void {
  activeLayers = normalizeDefinitions(definitions);
  for (const listener of listeners) listener();
}

export function getLayerDefinitions(): LayerDefinition[] {
  return activeLayers;
}

export function subscribeLayerDefinitions(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useLayerDefinitions(): LayerDefinition[] {
  return useSyncExternalStore(subscribeLayerDefinitions, getLayerDefinitions, getLayerDefinitions);
}

/** Normalize a backend layer value; empty becomes unclassified. */
export function normalizeLayer(raw?: string | null): LayerKey {
  const value = (raw ?? '').trim().toUpperCase();
  return value || UNCLASSIFIED_LAYER;
}

/** Translate a layer key for use in labels, titles and accessible names. */
export function layerLabel(layer: LayerKey, tr: (zh: string, en: string) => string): string {
  if (!layer || layer === UNCLASSIFIED_LAYER) return tr('未分层', 'Unclassified');
  const definition = activeLayers.find((item) => item.code === layer);
  if (!definition) return layer;
  return tr(definition.name, definition.name_en || definition.name);
}

export function layerColor(layer: LayerKey): string {
  return activeLayers.find((item) => item.code === layer)?.color || '#64748B';
}

export function layerDarkColor(layer: LayerKey): string {
  const definition = activeLayers.find((item) => item.code === layer);
  return definition?.dark_color || definition?.color || '#94A3B8';
}

/** CSS custom property carrying a layer's light/dark colour (see LayerThemeStyle). */
export function layerSlug(layer: LayerKey): string {
  return layer.toLowerCase().replace(/[^a-z0-9_-]/g, '-');
}

export function layerColorVar(layer: LayerKey): string {
  return `var(--cmdb-layer-${layerSlug(layer)})`;
}

/** Numeric rank of a layer in the configured display order (U is last). */
export function layerSortValue(layer: LayerKey): number {
  if (layer === UNCLASSIFIED_LAYER) return activeLayers.length + 1;
  const index = activeLayers.findIndex((item) => item.code === layer);
  return index >= 0 ? index : activeLayers.length;
}

/** Present layers in configured order; unknown codes follow, U is last. */
export function sortLayerKeys(keys: Iterable<LayerKey>): LayerKey[] {
  const present = new Set(keys);
  const rank = new Map(activeLayers.map((layer, index) => [layer.code, index]));
  const unknownRank = activeLayers.length;
  return [...present].sort((left, right) => {
    const leftRank = left === UNCLASSIFIED_LAYER ? unknownRank + 1 : (rank.get(left) ?? unknownRank);
    const rightRank = right === UNCLASSIFIED_LAYER ? unknownRank + 1 : (rank.get(right) ?? unknownRank);
    if (leftRank !== rightRank) return leftRank - rightRank;
    return left.localeCompare(right);
  });
}
