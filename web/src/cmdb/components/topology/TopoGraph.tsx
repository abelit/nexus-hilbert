import { useMemo } from 'react';

import type { CIType } from '../../api/citype';
import type { TopologyGraph } from '../../api/topology';
import {
  toViewGraph,
  type ExpandDirection,
  type ModelLookup,
  type ModelSource,
} from '../../lib/topology-view-graph';
import { TopologyCanvas, type CanvasSelectedNode } from './TopologyCanvas';

// The CMDB topology view keeps its own canvas: relation types, architecture
// layers and incremental expansion are CMDB concepts the generic /topology
// graph does not have. This adapter maps the saved-view payload and the model
// catalogue into shapes the canvas understands and re-exports the selection
// type the page already uses.

export type TopoSelectedNode = CanvasSelectedNode;

export function TopoGraph({
  graph,
  models,
  selectedID,
  onSelect,
  expandNode,
  onVisibleCounts,
}: {
  graph: TopologyGraph;
  models: CIType[];
  selectedID?: number | null;
  onSelect?(node: TopoSelectedNode): void;
  expandNode?(
    nodeID: number,
    direction: ExpandDirection,
    knownIDs: number[],
    offset?: number,
  ): Promise<TopologyGraph>;
  onVisibleCounts?(counts: { nodes: number; links: number }): void;
}) {
  const modelSource = useMemo<ModelSource>(() => {
    const source: Record<number, ModelLookup> = {};
    for (const model of models) {
      source[model.id] = {
        name: model.name,
        alias: model.alias,
        icon: model.icon,
        layer: model.layer,
      };
    }
    return source;
  }, [models]);
  const viewGraph = useMemo(() => toViewGraph(graph, modelSource, null), [graph, modelSource]);
  return (
    <div className="cmdb-topology-view h-full min-h-0 w-full">
      <TopologyCanvas
        graph={viewGraph}
        models={modelSource}
        selectedID={selectedID ?? null}
        onSelect={(node) => onSelect?.(node)}
        expandNode={expandNode}
        onVisibleCounts={onVisibleCounts}
      />
    </div>
  );
}
