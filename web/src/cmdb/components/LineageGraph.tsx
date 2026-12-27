import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Background, Controls, Handle, MarkerType, Position, ReactFlow, type Edge,
  type Node, type NodeProps, type ReactFlowInstance,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { Box, CircleDashed, Crosshair, X } from 'lucide-react';

import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';
import { useThemeMode } from '@/store/mode';
import type { LineageNode } from '../api/lineage';
import { normalizeLayer, type LayerKey } from '../lib/ci-layers';
import {
  lineageStatus,
  modelLabel,
  nodeLabel,
  placeLineage,
  placeLineageLayered,
  type LineageLayout,
  type Status,
  type TraceLink,
} from '../lib/lineage';
import { LayerChip, LayerLegend } from './LayerChip';

const strokes = {
  established: ['ok', ''], pending: ['warn', '7 4'], missing: ['danger', '2 5'], mapping: ['info', '9 3 2 3'],
};

type CardNode = Node<{ title: string; subtitle: string; layer: LayerKey; root: boolean; missing: boolean; active: boolean }>;

function LineageCard({ data }: NodeProps<CardNode>) {
  const Icon = data.missing ? CircleDashed : data.root ? Crosshair : Box;
  return (
    <div className={cn('flex w-48 items-center gap-2 rounded-lg border bg-card p-2.5 text-text shadow-sm',
      data.missing ? 'border-dashed border-danger/70' : data.root ? 'border-accent' : 'border-border',
      data.active && 'ring-2 ring-accent/40')}>
      <Handle type="target" position={Position.Left} className="!opacity-0" />
      <Icon size={16} className={cn('shrink-0', data.missing ? 'text-danger' : data.root ? 'text-accent' : 'text-text-muted')} />
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-1">
          <LayerChip layer={data.layer} />
          <div className="truncate text-xs font-semibold" title={data.title}>{data.title}</div>
        </div>
        <div className="mt-1 truncate text-[11px] text-text-muted" title={data.subtitle}>{data.subtitle}</div>
      </div>
      <Handle type="source" position={Position.Right} className="!opacity-0" />
    </div>
  );
}

const nodeTypes = { lineage: LineageCard };

export function LineageGraph({ root, byID, links, highlight, focus, center, layout, fullscreen, onEdge, onNode, onExitFullscreen }: {
  root: number;
  byID: Map<number, LineageNode>;
  links: TraceLink[];
  highlight: Status | 'all';
  focus: TraceLink | number;
  center: number;
  layout: LineageLayout;
  fullscreen?: boolean;
  onEdge(link: TraceLink): void;
  onNode(id: number): void;
  onExitFullscreen?(): void;
}) {
  const { tr } = useI18n();
  const { resolved } = useThemeMode();
  const [flow, setFlow] = useState<ReactFlowInstance<CardNode> | null>(null);
  const canvas = useRef<HTMLDivElement>(null);
  const { placed, layers } = useMemo(() => {
    if (layout !== 'layered') {
      return {
        placed: placeLineage(root, links),
        layers: [] as Array<{ layer: LayerKey; count: number }>,
      };
    }
    const gapLayers = new Map<number, string>();
    for (const link of links) {
      if (link.gap) gapLayers.set(Math.min(link.source, link.target), link.gap.layer ?? '');
    }
    const placedLayered = placeLineageLayered(
      root,
      links,
      (id) => byID.get(id)?.layer ?? gapLayers.get(id),
    );
    return { placed: placedLayered.nodes, layers: placedLayered.layers };
  }, [byID, layout, links, root]);

  const { nodes, edges, byKey, placeholders } = useMemo(() => {
    const byKey = new Map(links.map((link) => [link.key, link]));
    const placeholders = new Map<number, TraceLink>();
    const active = typeof focus === 'number' ? [focus] : [focus.source, focus.target];
    const labels = lineageStatus(tr);
    const edges: Edge[] = links.map((link) => {
      if (link.gap) placeholders.set(Math.min(link.source, link.target), link);
      const [token, dash] = strokes[link.status];
      const color = `rgb(var(--${token}))`;
      const selected = typeof focus !== 'number' && link.key === focus.key;
      const muted = !selected && highlight !== 'all' && link.status !== highlight;
      // A mapping can have the same two endpoints as a CONTAINS edge.
      const mapping = link.status === 'mapping';
      return {
        id: link.key, source: String(link.source), target: String(link.target),
        type: mapping ? 'smoothstep' : 'default',
        markerEnd: mapping ? undefined : { type: MarkerType.ArrowClosed, color },
        style: { stroke: color, strokeDasharray: dash, strokeWidth: selected ? 3 : 1.7, opacity: muted ? 0.22 : 1 },
        label: mapping ? labels.mapping : link.predicate,
        labelStyle: { fontSize: 10, fill: color, opacity: muted ? 0.3 : 1, transform: mapping ? 'translateY(15px)' : undefined },
        labelBgStyle: { fill: 'rgb(var(--card))', opacity: muted ? 0.4 : 0.96 },
        ariaLabel: `${labels[link.status]} ${link.predicate}`,
        zIndex: selected ? 1 : 0,
      };
    });
    const nodes: CardNode[] = placed.map(({ id, x, y }) => {
      const n = byID.get(id);
      const gap = placeholders.get(id)?.gap;
      const title = n ? n.name || `CI #${id}` : modelLabel(gap?.model || '', tr);
      const subtitle = n ? [nodeLabel(n, tr), `#${id}`, n.environment].filter(Boolean).join(' · ')
        : `${labels.missing} · ${gap?.rule}`;
      const layer = normalizeLayer(n?.layer ?? gap?.layer);
      return {
        id: String(id), position: { x: x * 1.35, y: y * 1.15 }, type: 'lineage', width: 192, height: 58,
        ariaLabel: `${title} · ${subtitle}`,
        data: { title, subtitle, layer, root: id === root, missing: id < 0, active: active.includes(id) },
      };
    });
    return { nodes, edges, byKey, placeholders };
  }, [byID, focus, highlight, links, placed, root, tr]);

  // Start close enough to read the root and its neighbours, even on a
  // domain with hundreds of CIs. Fit-view still covers every column.
  useEffect(() => {
    if (!flow || !canvas.current) return;
    const ids = typeof focus === 'number' ? [focus] : [focus.source, focus.target];
    if (focus === root) {
      for (const link of links) {
        if (link.source === root || link.target === root) ids.push(link.source, link.target);
      }
    }
    const targets = [...new Set(ids)].map((id) => ({ id: String(id) }));
    const resize = new ResizeObserver(() => {
      void flow.fitView({ nodes: targets, padding: 0.12, minZoom: 0.62, maxZoom: 1.1 });
    });
    resize.observe(canvas.current);
    return () => resize.disconnect();
  }, [flow, focus, layout, links, root, center]);

  return (
    <div
      ref={canvas}
      className={cn(
        'cmdb-lineage-graph relative h-[400px] min-w-0 bg-bg lg:h-[clamp(360px,48vh,680px)]',
        fullscreen && 'is-fullscreen',
      )}
      data-testid="lineage-graph"
      data-fullscreen={fullscreen ? 'true' : 'false'}
    >
      {fullscreen && (
        <div className="absolute end-3 top-3 z-20 rounded-full border border-border bg-card p-1 shadow-sm">
          <Button
            autoFocus
            variant="plain"
            size="sm"
            type="button"
            aria-label={tr('关闭全屏', 'Close fullscreen')}
            title={tr('关闭全屏', 'Close fullscreen')}
            onClick={onExitFullscreen}
            className="inline-flex size-7 items-center justify-center p-0"
          >
            <X size={13} aria-hidden="true" />
          </Button>
        </div>
      )}
      {layout === 'layered' && (
        <LayerLegend
          layers={layers.map((item) => item.layer)}
          counts={new Map(layers.map((item) => [item.layer, item.count]))}
          className="pointer-events-none absolute left-2 top-2 z-10 max-w-[calc(100%-1rem)]"
        />
      )}
      <ReactFlow<CardNode>
        nodes={nodes} edges={edges} nodeTypes={nodeTypes} colorMode={resolved}
        nodesDraggable={false} nodesConnectable={false} minZoom={0.025} maxZoom={2}
        onInit={setFlow} onlyRenderVisibleElements={nodes.length > 100}
        onNodeClick={(_, node) => {
          const id = Number(node.id);
          const gap = placeholders.get(id);
          if (gap) onEdge(gap);
          else if (id > 0) onNode(id);
        }}
        onEdgeClick={(_, edge) => {
          const link = byKey.get(edge.id);
          if (link) onEdge(link);
        }}
        fitView fitViewOptions={{ padding: 0.12 }} proOptions={{ hideAttribution: true }}
      >
        <Background />
        <Controls showInteractive={false} />
      </ReactFlow>
    </div>
  );
}
