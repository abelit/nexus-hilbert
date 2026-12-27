import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MarkerType,
  MiniMap,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type NodeChange,
  type NodeProps,
  type ReactFlowInstance,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';

import { Checkbox } from '@/components/ui/Checkbox';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';
import { useThemeMode } from '@/store/mode';

import { layerColorVar, layerLabel, type LayerKey } from '../../lib/ci-layers';
import {
  MODEL_NODE_HEIGHT,
  MODEL_NODE_WIDTH,
  layeredModelGraphKeys,
  layeredModelGraphLanes,
  layeredModelGraphRoutes,
  nodeNeighbourhood,
  type LayoutMode,
  type ModelGraph,
  type Position as ModelPosition,
} from '../../lib/model-relation-graph';
import { cardinalityLabel } from '../../lib/relation';
import { CMDBIcon } from '../CMDBIcon';
import { LayerChip, LayerLegend } from '../LayerChip';
import { RelationGraphEdge } from './RelationGraphEdge';

// The model-relation canvas.
//
// CANTOR DREW THE CI-TYPE GRAPH WITH REACT FLOW and laid it out by a selectable
// algorithm; this keeps that interaction and adds two things the console needs:
// a saved definition stays highlighted, and edit mode selects a set of models
// with checkboxes instead of a separate form. The graph is a controlled list of
// nodes with local drag overrides, so changing the selection never snaps a node
// the operator has positioned.

const LEVEL_COLORS = ['#4f46e5', '#0ea5e9', '#8b5cf6', '#14b8a6', '#f59e0b', '#64748b'];
const NODE_WIDTH = MODEL_NODE_WIDTH;
const NODE_HEIGHT = MODEL_NODE_HEIGHT;
const HIDDEN_HANDLE_STYLE = { visibility: 'hidden' as const };

/**
 * Edges meet the side of the card that faces their other end.
 *
 * A radial tree has children on every side of a parent; keeping the single
 * left-to-right handle pair there would loop every west-bound edge around the
 * card. The node owns four hidden handles and each edge picks one by geometry.
 */
function handlePair(from: ModelPosition, to: ModelPosition): {
  sourceHandle: string;
  targetHandle: string;
} {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  if (Math.abs(dx) >= Math.abs(dy)) {
    return dx >= 0
      ? { sourceHandle: 'source-right', targetHandle: 'target-left' }
      : { sourceHandle: 'source-left', targetHandle: 'target-right' };
  }
  return dy >= 0
    ? { sourceHandle: 'source-bottom', targetHandle: 'target-top' }
    : { sourceHandle: 'source-top', targetHandle: 'target-bottom' };
}

function edgeTypeForLayout(mode: LayoutMode): string {
  switch (mode) {
    case 'radial':
    case 'concentric':
      return 'straight';
    case 'mindmap':
      return 'simplebezier';
    case 'layered':
      return 'smoothstep';
    case 'tree':
    default:
      return 'smoothstep';
  }
}

type ModelNodeData = {
  label: string;
  icon?: string;
  layer: LayerKey;
  layered: boolean;
  level: number;
  editMode: boolean;
  selected: boolean;
  inDefinition: boolean;
  focused: boolean;
  dimmed: boolean;
};

type LaneNodeData = {
  label: string;
};

type GraphNodeData = ModelNodeData | LaneNodeData;
type GraphNode = Node<GraphNodeData>;

function LayerLane({ data }: NodeProps<Node<LaneNodeData>>) {
  return (
    <div
      className="h-full w-full rounded-xl border border-border/60 bg-card/45"
      aria-hidden="true"
    >
      <span className="block px-3 pt-2 font-mono text-[11px] font-medium tracking-[0.04em] text-text-muted">
        {data.label}
      </span>
    </div>
  );
}

const ToggleContext = createContext<(id: number) => void>(() => {});

function ModelNode({ id, data }: NodeProps<Node<ModelNodeData>>) {
  const { tr } = useI18n();
  const toggle = useContext(ToggleContext);
  const color = data.layered
    ? layerColorVar(data.layer)
    : LEVEL_COLORS[Math.min(Math.abs(data.level), LEVEL_COLORS.length - 1)];
  const accent = data.selected || data.inDefinition;
  return (
    <div
      style={{
        width: NODE_WIDTH,
        height: NODE_HEIGHT,
        borderColor: accent ? '#6366f1' : color,
        boxShadow: data.focused
          ? '0 0 0 3px rgb(99 102 241 / 0.32)'
          : accent
            ? '0 0 0 2px rgb(99 102 241 / 0.25)'
            : undefined,
        opacity: data.dimmed ? 0.32 : 1,
      }}
      className={cn(
        'flex items-center gap-1.5 rounded-lg border-2 bg-card px-2.5 text-text shadow-sm transition-[opacity,border-color] duration-150',
        data.editMode ? 'cursor-default' : 'cursor-pointer',
      )}
      title={data.editMode ? undefined : tr('查看模型详情并高亮上下游', 'View model details and highlight upstream/downstream')}
    >
      <Handle id="target-left" type="target" position={Position.Left} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="target-top" type="target" position={Position.Top} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="target-right" type="target" position={Position.Right} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="target-bottom" type="target" position={Position.Bottom} style={HIDDEN_HANDLE_STYLE} />
      {data.editMode && (
        <span
          className="nodrag inline-flex shrink-0"
          onPointerDown={(event) => event.stopPropagation()}
          onClick={(event) => event.stopPropagation()}
        >
          <Checkbox
            checked={data.selected}
            onCheckedChange={() => toggle(Number(id))}
            aria-label={tr(`选择模型 ${data.label}`, `Select model ${data.label}`)}
            className="size-4"
          />
        </span>
      )}
      <CMDBIcon value={data.icon} size={16} label={data.label} />
      <LayerChip layer={data.layer} />
      <span className="min-w-0 flex-1 truncate text-xs" title={data.label}>
        {data.label}
      </span>
      <Handle id="source-left" type="source" position={Position.Left} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="source-top" type="source" position={Position.Top} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="source-right" type="source" position={Position.Right} style={HIDDEN_HANDLE_STYLE} />
      <Handle id="source-bottom" type="source" position={Position.Bottom} style={HIDDEN_HANDLE_STYLE} />
    </div>
  );
}

const nodeTypes = { model: ModelNode, lane: LayerLane };
const edgeTypes = { relation: RelationGraphEdge };

export function RelationGraph({
  graph,
  positions,
  layoutMode,
  editMode,
  selectedNodes,
  highlightedNodes,
  highlightedPairs,
  activeNodeID,
  focusIDs,
  focusKey,
  resetKey,
  fullscreen,
  onToggleNode,
  onOpenNode,
  onCloseNode,
}: {
  graph: ModelGraph;
  positions: Map<number, ModelPosition>;
  layoutMode: LayoutMode;
  editMode: boolean;
  selectedNodes: ReadonlySet<number>;
  highlightedNodes: ReadonlySet<number>;
  highlightedPairs: ReadonlySet<string>;
  /** Node whose detail preview is open; highlights its full upstream/downstream slice. */
  activeNodeID?: number | null;
  /** The nodes to frame when the definition or layout changes. */
  focusIDs: number[];
  /** Changes only on a definition/layout change, not on every tick. */
  focusKey: string;
  /** Incremented by the page's "reset layout" action. */
  resetKey: number;
  /** The page's fixed overlay is open; refit once the viewport changes. */
  fullscreen?: boolean;
  onToggleNode(id: number): void;
  /** View mode: open the model preview card for this node. */
  onOpenNode(id: number): void;
  /** Dismiss the preview when the canvas background is clicked. */
  onCloseNode(): void;
}) {
  const { tr } = useI18n();
  const { resolved } = useThemeMode();
  const isLight = resolved === 'light';
  const flowRef = useRef<ReactFlowInstance<GraphNode, Edge> | null>(null);
  const [ready, setReady] = useState(false);
  const [dragged, setDragged] = useState<Record<number, ModelPosition>>({});
  const lastReset = useRef(resetKey);
  const focusRef = useRef(focusIDs);
  focusRef.current = focusIDs;
  const layerKeys = useMemo(
    () => (layoutMode === 'layered' ? layeredModelGraphKeys(graph) : []),
    [graph, layoutMode],
  );
  const lanes = useMemo(
    () => (layoutMode === 'layered' ? layeredModelGraphLanes(graph, positions) : []),
    [graph, layoutMode, positions],
  );
  const focused = useMemo(() => {
    if (editMode || activeNodeID == null) return null;
    if (!graph.nodes.some((node) => node.id === activeNodeID)) return null;
    return nodeNeighbourhood(graph, activeNodeID);
  }, [activeNodeID, editMode, graph]);
  const highlightNodes = focused ? focused.nodes : highlightedNodes;
  const highlightPairs = focused ? focused.pairs : highlightedPairs;

  // A new layout is authoritative; manual drags belong to the old one.
  useEffect(() => {
    setDragged({});
  }, [positions]);

  // Reset keeps the same positions map, so it clears the drags explicitly.
  useEffect(() => {
    if (lastReset.current === resetKey) return;
    lastReset.current = resetKey;
    setDragged({});
  }, [resetKey]);

  const nodes = useMemo<GraphNode[]>(() => {
    const laneNodes: Node<LaneNodeData>[] = lanes.map((lane) => {
      const label = lane.layerKeys.length > 1
        ? lane.layerKeys.join(' / ') === 'G/O'
          ? `${lane.layerKeys.join(' / ')} ${tr('治理与观测', 'Governance & observability')}`
          : lane.layerKeys.map((layer) => `${layer} ${layerLabel(layer, tr)}`).join(' / ')
        : `${lane.layerKeys[0]} ${layerLabel(lane.layerKeys[0], tr)}`;
      return {
        id: `lane:${lane.key}`,
        type: 'lane',
        position: { x: lane.x, y: lane.y },
        data: { label },
        draggable: false,
        selectable: false,
        connectable: false,
        focusable: false,
        zIndex: -1,
        width: lane.width,
        height: lane.height,
        style: { width: lane.width, height: lane.height, pointerEvents: 'none' },
      };
    });
    const modelNodes = graph.nodes.map((node) => {
      const inDefinition = highlightNodes.has(node.id);
      return {
        id: String(node.id),
        type: 'model',
        position: dragged[node.id] ?? positions.get(node.id) ?? { x: 0, y: 0 },
        data: {
          label: node.label,
          icon: node.icon,
          layer: node.layer,
          layered: layoutMode === 'layered',
          level: node.level,
          editMode,
          selected: selectedNodes.has(node.id),
          inDefinition,
          focused: focused != null && activeNodeID === node.id,
          dimmed: !editMode && highlightNodes.size > 0 && !inDefinition,
        },
      } satisfies Node<ModelNodeData>;
    });
    return [...laneNodes, ...modelNodes];
  }, [activeNodeID, dragged, editMode, focused, graph.nodes, highlightNodes, lanes, layoutMode, positions, selectedNodes, tr]);

  const edges = useMemo<Edge[]>(() => {
    const hasHighlight = highlightNodes.size > 0 || highlightPairs.size > 0;
    // A dense estate is unreadable when every relation carries a label. Keep
    // labels for small graphs and for the chain that is currently highlighted.
    const showLabels = graph.links.length <= 28;
    const pathType = edgeTypeForLayout(layoutMode);
    const positionOf = (id: number) => dragged[id] ?? positions.get(id) ?? { x: 0, y: 0 };
    const effectivePositions = new Map<number, ModelPosition>();
    for (const node of graph.nodes) effectivePositions.set(node.id, positionOf(node.id));
    const layeredRoutes = layoutMode === 'layered'
      ? layeredModelGraphRoutes(graph, effectivePositions)
      : null;
    return graph.links.map((link) => {
      const key = `${link.from}:${link.to}`;
      const active = highlightPairs.has(key);
      // In edit mode every edge stays readable; in view mode a selected
      // definition recedes the rest of the estate.
      const dimmed = !editMode && hasHighlight && !active;
      const route = layeredRoutes?.get(link.id);
      const handles = route
        ? { sourceHandle: route.sourceHandle, targetHandle: route.targetHandle }
        : handlePair(positionOf(link.from), positionOf(link.to));
      // Edge and chip use the relation type's configured colour. The active
      // definition is still distinguishable by width and its always-on label.
      const edgeColor = link.color || '#94a3b8';
      return {
        id: link.id,
        source: String(link.from),
        target: String(link.to),
        sourceHandle: handles.sourceHandle,
        targetHandle: handles.targetHandle,
        // The shared chip carries the relation name and the cardinality badge.
        type: 'relation',
        data: {
          name: link.label,
          cardinality: cardinalityLabel(link.constraint ?? '') ?? undefined,
          color: edgeColor,
          showLabel: !dimmed && (active || showLabels),
          pathType,
          ...(route ? { points: route.points, labelPoint: route.label } : {}),
        },
        markerEnd: { type: MarkerType.ArrowClosed, color: edgeColor },
        style: {
          stroke: edgeColor,
          strokeWidth: active ? 2.4 : 1.5,
          opacity: dimmed ? 0.16 : 1,
        },
      };
    });
  }, [dragged, editMode, graph, highlightNodes, highlightPairs, layoutMode, positions]);

  const onNodesChange = useCallback((changes: NodeChange[]) => {
    setDragged((current) => {
      let next = current;
      for (const change of changes) {
        if (change.type !== 'position' || !change.position) continue;
        if (String(change.id).startsWith('lane:')) continue;
        if (next === current) next = { ...current };
        next[Number(change.id)] = change.position;
      }
      return next;
    });
  }, []);

  useEffect(() => {
    const frame = requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        // Fit the positions this layout produced, not React Flow's measured
        // store: a selection can change positions and focus in the same tick,
        // and the store may still hold the previous layout's measurements.
        const ids = focusRef.current.length > 0 ? focusRef.current : graph.nodes.map((node) => node.id);
        let minX = Number.POSITIVE_INFINITY;
        let minY = Number.POSITIVE_INFINITY;
        let maxX = Number.NEGATIVE_INFINITY;
        let maxY = Number.NEGATIVE_INFINITY;
        for (const id of ids) {
          const position = positions.get(id);
          if (!position) continue;
          minX = Math.min(minX, position.x);
          minY = Math.min(minY, position.y);
          maxX = Math.max(maxX, position.x + NODE_WIDTH);
          maxY = Math.max(maxY, position.y + NODE_HEIGHT);
        }
        if (Number.isFinite(minX) && Number.isFinite(minY)) {
          flowRef.current?.fitBounds(
            { x: minX, y: minY, width: maxX - minX, height: maxY - minY },
            { padding: focusRef.current.length > 0 ? 0.25 : 0.12, duration: 220 },
          );
        } else {
          flowRef.current?.fitView({ padding: 0.2, duration: 220 });
        }
      }),
    );
    return () => cancelAnimationFrame(frame);
    // `focusKey` changes when the definition or layout changes; a per-click
    // selection must not move the viewport.
  }, [focusKey, fullscreen, graph.nodes, positions, ready]);

  return (
    <ToggleContext.Provider value={onToggleNode}>
      <div
        className="cmdb-relation-graph relative h-full min-h-0 w-full"
        data-fullscreen={fullscreen ? 'true' : 'false'}
      >
        {layoutMode === 'layered' && (
          <LayerLegend
            layers={layerKeys}
            className="pointer-events-none absolute left-3 top-3 z-20 max-w-[calc(100%-1.5rem)]"
          />
        )}
        <ReactFlow<GraphNode>
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          onNodesChange={onNodesChange}
          onNodeClick={(_, node) => {
            if (node.type === 'lane') return;
            if (editMode) onToggleNode(Number(node.id));
            else onOpenNode(Number(node.id));
          }}
          onPaneClick={onCloseNode}
          onInit={(instance) => {
            flowRef.current = instance;
            setReady(true);
          }}
          nodesConnectable={false}
          elementsSelectable={false}
          proOptions={{ hideAttribution: true }}
          minZoom={0.15}
          maxZoom={2}
          style={{ background: isLight ? '#fafafa' : '#09090b' }}
        >
          <Background
            variant={BackgroundVariant.Dots}
            color={isLight ? '#d4d4d8' : '#27272a'}
            gap={20}
          />
          {/* A focused chain is a small viewport inside a much larger graph;
              the minimap then renders as one grey mask over the chain. */}
          {focusIDs.length === 0 && (
            <MiniMap
              style={{ width: 132, height: 88 }}
              maskColor={isLight ? 'rgba(15, 23, 42, 0.10)' : 'rgba(0, 0, 0, 0.45)'}
              nodeColor={(node) => {
                if (node.type === 'lane') return 'transparent';
                const level = (node.data as ModelNodeData).level ?? 0;
                return LEVEL_COLORS[level % LEVEL_COLORS.length] ?? '#a1a1aa';
              }}
              nodeStrokeColor="rgba(0,0,0,0.35)"
              nodeStrokeWidth={1}
              nodeBorderRadius={3}
              pannable
              zoomable
            />
          )}
          <Controls showInteractive={false} />
        </ReactFlow>
      </div>
    </ToggleContext.Provider>
  );
}
