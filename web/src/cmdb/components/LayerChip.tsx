import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { layerLabel, useLayerDefinitions, type LayerKey } from '../lib/ci-layers';

// The architectural layer of a model or instance, using the atlas L1–L7/G/O/X
// palette. U marks a model that is not in the design dictionary yet; it renders
// no chip so an operator never mistakes an invented key for an official level.

export function LayerChip({ layer, className }: { layer: LayerKey; className?: string }) {
  useLayerDefinitions();
  const { tr } = useI18n();
  // A model outside the dictionary has no official layer key; omit the chip
  // instead of printing a dash that reads as a missing value elsewhere.
  if (layer === 'U') return null;
  return (
    <span
      className={cn('cmdb-layer cmdb-layer-chip', className)}
      data-layer={layer}
      title={`${layer} · ${layerLabel(layer, tr)}`}
    >
      {layer}
    </span>
  );
}

/** Column legend for the layered graph layouts. */
export function LayerLegend({
  layers,
  counts,
  className,
}: {
  layers: LayerKey[];
  counts?: ReadonlyMap<LayerKey, number>;
  className?: string;
}) {
  useLayerDefinitions();
  const { tr } = useI18n();
  if (layers.length === 0) return null;
  return (
    <div
      className={cn('flex flex-wrap items-center gap-1', className)}
      role="list"
      aria-label={tr('层级图例', 'Layer legend')}
    >
      {layers.map((layer) => (
        <span
          key={layer}
          role="listitem"
          className="cmdb-layer inline-flex items-center gap-1 rounded-md border border-border/70 bg-card/90 px-1.5 py-0.5 text-[10px] shadow-sm backdrop-blur"
          data-layer={layer}
        >
          <LayerChip layer={layer} />
          <span className="cmdb-layer-text font-medium">{layerLabel(layer, tr)}</span>
          {counts?.get(layer) !== undefined && (
            <span className="tabular-nums text-text-faint">{counts.get(layer)}</span>
          )}
        </span>
      ))}
    </div>
  );
}
