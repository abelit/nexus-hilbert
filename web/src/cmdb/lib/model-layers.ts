import type { CIType } from '../api/citype';

import { getLayerDefinitions, normalizeLayer, type LayerDefinition, type LayerKey } from './ci-layers';

// Architectural layers → sections for the model list.
//
// The model rows already carry their layer code; this joins them with the
// configurable layer catalog for labels and display order. Unlike model groups,
// layer sections are derived state: moving a model between layers is a model
// edit, not a drag in the list.

export type ModelLayerSection = {
  key: string;
  layer: LayerKey;
  name: string;
  rows: CIType[];
};

/** The same order the flat list uses, so switching modes does not reorder rows. */
function compareModels(left: CIType, right: CIType): number {
  return left.order - right.order || left.name.localeCompare(right.name);
}

export function layerModels(
  models: CIType[],
  tr: (zh: string, en: string) => string,
  definitions: readonly LayerDefinition[] = getLayerDefinitions(),
): ModelLayerSection[] {
  if (models.length === 0) return [];

  const buckets = new Map<LayerKey, CIType[]>();
  for (const model of models) {
    const layer = normalizeLayer(model.layer);
    const rows = buckets.get(layer);
    if (rows) rows.push(model);
    else buckets.set(layer, [model]);
  }

  const ordered = [...definitions].sort((left, right) => left.order - right.order || left.code.localeCompare(right.code));
  const byCode = new Map(ordered.map((definition, index) => [definition.code, { definition, index }]));
  const unknownRank = ordered.length;
  const keys = [...buckets.keys()].sort((left, right) => {
    const leftRank = left === 'U' ? unknownRank + 1 : (byCode.get(left)?.index ?? unknownRank);
    const rightRank = right === 'U' ? unknownRank + 1 : (byCode.get(right)?.index ?? unknownRank);
    if (leftRank !== rightRank) return leftRank - rightRank;
    return left.localeCompare(right);
  });

  return keys.map((layer) => {
    const definition = byCode.get(layer)?.definition;
    return {
      key: `layer:${layer}`,
      layer,
      name:
        layer === 'U'
          ? tr('未分层', 'Unclassified')
          : definition
            ? tr(definition.name, definition.name_en || definition.name)
            : layer,
      rows: (buckets.get(layer) ?? []).sort(compareModels),
    };
  });
}
