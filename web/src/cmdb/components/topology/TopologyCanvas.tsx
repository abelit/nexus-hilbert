import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react';
import {
  Background,
  BackgroundVariant,
  MarkerType,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  applyNodeChanges,
  useReactFlow,
  type Edge,
  type EdgeTypes,
  type Node,
  type NodeChange,
  type NodeTypes,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import {
  Crosshair,
  Download,
  Eye,
  EyeOff,
  Layers,
  ListTree,
  Loader2,
  Map as MapIcon,
  Maximize2,
  RefreshCw,
  RotateCcw,
  Search,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';


import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { describeError } from '../../api/http';
import type { TopologyGraph } from '../../api/topology';
import { useLayerDefinitions, layerColor } from '../../lib/ci-layers';
import {
  MAX_VISIBLE_NODES,
  NODE_HEIGHT,
  NODE_WIDTH,
  layoutGraph,
  loadedExpansionCounts,
  matchNodes,
  mergeGraphs,
  neighborSet,
  rootNodeIDs,
  toViewGraph,
  visibleSubgraph,
  type ExpandDirection,
  type ExpandKey,
  type LayoutMode,
  type LayoutPosition,
  type ModelSource,
  type ViewGraph,
  type ViewGraphLink,
} from '../../lib/topology-view-graph';
import { downloadTopologyPng } from '../model-relations/model-topology-export';
import { useToast } from '../Toast';
import { CanvasStateContext, createCanvasStateStore } from './canvasState';
import { TopologyViewEdge, type ViewEdgePayload } from './TopologyViewEdge';
import { TopologyViewNodeView, type ViewNodeBadge, type ViewNodePayload } from './TopologyViewNode';

export type CanvasSelectedNode = { id: number; typeID: number; name: string };

export type TopologyCanvasProps = {
  graph: ViewGraph;
  models: ModelSource;
  selectedID: number | null;
  onSelect(node: CanvasSelectedNode): void;
  expandNode?(
    nodeID: number,
    direction: ExpandDirection,
    knownIDs: number[],
    offset?: number,
  ): Promise<TopologyGraph>;
  onVisibleCounts?(counts: { nodes: number; links: number }): void;
};

const nodeTypes = { viewNode: TopologyViewNodeView } as unknown as NodeTypes;
const edgeTypes = { viewEdge: TopologyViewEdge } as unknown as EdgeTypes;
const ZOOM_LABEL_THRESHOLD = 0.65;
const COARSE_QUERY = '(pointer: coarse)';

function facingSides(
  source: LayoutPosition | undefined,
  target: LayoutPosition | undefined,
): ['left' | 'right' | 'top' | 'bottom', 'left' | 'right' | 'top' | 'bottom'] {
  if (!source || !target) return ['right', 'left'];
  const dx = target.x - source.x;
  const dy = target.y - source.y;
  if (Math.abs(dx) / NODE_WIDTH >= Math.abs(dy) / NODE_HEIGHT) {
    return dx >= 0 ? ['right', 'left'] : ['left', 'right'];
  }
  return dy >= 0 ? ['bottom', 'top'] : ['top', 'bottom'];
}

function badgeFor(
  nodeID: number,
  direction: ExpandDirection,
  graph: ViewGraph,
  expanded: Set<string>,
  expanding: Set<string>,
  visibleIDs: Set<number>,
  canExpand: boolean,
): ViewNodeBadge {
  const key = `${nodeID}:${direction}`;
  if (expanding.has(key)) return { kind: 'loading' };
  if (expanded.has(key)) return { kind: 'expanded' };
  if (!canExpand) return { kind: 'none' };
  const node = graph.nodes.get(nodeID);
  const server = direction === 'children'
    ? node?.expand?.children ?? 0
    : node?.expand?.parents ?? 0;
  const loaded = loadedExpansionCounts(graph, nodeID, direction, visibleIDs);
  const count = Math.max(server, loaded);
  return count > 0 ? { kind: 'count', count } : { kind: 'none' };
}

export function TopologyCanvas(props: TopologyCanvasProps) {
  return (
    <ReactFlowProvider>
      <TopologyCanvasInner {...props} />
    </ReactFlowProvider>
  );
}

function TopologyCanvasInner({
  graph,
  models,
  selectedID,
  onSelect,
  expandNode,
  onVisibleCounts,
}: TopologyCanvasProps) {
  const { tr } = useI18n();
  const toast = useToast();
  const flow = useReactFlow();
  const store = useMemo(() => createCanvasStateStore(), []);
  const containerRef = useRef<HTMLDivElement>(null);
  const fullscreenButtonRef = useRef<HTMLButtonElement>(null);
  const generation = useRef(0);
  const pinnedRef = useRef<number | null>(null);
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const draggedRef = useRef<Map<number, { x: number; y: number }>>(new Map());
  const expandTotalsRef = useRef<Record<string, number>>({});
  const layerDefinitions = useLayerDefinitions();
  const layerSignature = layerDefinitions
    .map((layer) => `${layer.code}:${layer.color}:${layer.dark_color}`)
    .join('|');

  const [mergedGraph, setMergedGraph] = useState<ViewGraph>(graph);
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [expanding, setExpanding] = useState<Set<string>>(() => new Set());
  const [layoutMode, setLayoutMode] = useState<LayoutMode>('layered');
  const [labelsOff, setLabelsOff] = useState(false);
  const [zoomOk, setZoomOk] = useState(true);
  const [query, setQuery] = useState('');
  const [fullscreen, setFullscreen] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [showMinimap, setShowMinimap] = useState(
    () => window.matchMedia?.(`(min-width: 1024px)`)?.matches !== false,
  );
  const [layoutNonce, setLayoutNonce] = useState(0);
  const [nodes, setNodes] = useState<Node<ViewNodePayload>[]>([]);
  const mergedGraphRef = useRef(mergedGraph);
  mergedGraphRef.current = mergedGraph;
  const expandedRef = useRef(expanded);
  expandedRef.current = expanded;
  const coarsePointer = useMemo(
    () => window.matchMedia?.(COARSE_QUERY)?.matches === true,
    [],
  );

  // A new initial graph is a new view or a refresh: drop every expansion and
  // focus so a late response cannot paint over it.
  useEffect(() => {
    generation.current += 1;
    const emptyExpanded = new Set<string>();
    mergedGraphRef.current = graph;
    expandedRef.current = emptyExpanded;
    expandTotalsRef.current = {};
    draggedRef.current = new Map();
    setMergedGraph(graph);
    setExpanded(emptyExpanded);
    setExpanding(new Set());
    setQuery('');
    pinnedRef.current = null;
    store.update({
      focusedID: null,
      neighborIDs: new Set(),
      searchActive: false,
      searchMatches: new Set(),
    });
  }, [graph, store]);

  useEffect(() => {
    store.update({ selectedID });
  }, [selectedID, store]);

  const rootIDs = useMemo(() => rootNodeIDs(mergedGraph), [mergedGraph]);
  const visible = useMemo(
    () => visibleSubgraph(mergedGraph, expanded, rootIDs),
    [mergedGraph, expanded, rootIDs],
  );

  const tooManyNodes = visible.nodes.size > MAX_VISIBLE_NODES;
  const positions = useMemo(
    () =>
      tooManyNodes
        ? new Map<number, LayoutPosition>()
        : layoutGraph([...visible.nodes.values()], visible.links, rootIDs, layoutMode),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [visible, layoutMode, layerSignature, tooManyNodes],
  );

  const visibleRef = useRef(visible);
  visibleRef.current = visible;

  useEffect(() => {
    onVisibleCounts?.({ nodes: visible.nodes.size, links: visible.links.length });
  }, [visible, onVisibleCounts]);

  useEffect(() => {
    const snapshot = store.getSnapshot();
    if (snapshot.focusedID === null) return;
    if (!visible.nodes.has(snapshot.focusedID)) {
      pinnedRef.current = null;
      store.update({ focusedID: null, neighborIDs: new Set() });
      return;
    }
    store.update({ neighborIDs: neighborSet(visible.links, snapshot.focusedID) });
  }, [visible, store]);

  const tooDenseForLabels = visible.nodes.size > 150;

  useEffect(() => {
    store.update({ labelsVisible: !labelsOff && zoomOk && !tooDenseForLabels });
  }, [labelsOff, zoomOk, tooDenseForLabels, store]);

  useEffect(() => {
    const trimmed = query.trim();
    if (!trimmed) {
      store.update({ searchActive: false, searchMatches: new Set() });
      return;
    }
    store.update({ searchActive: true, searchMatches: matchNodes(visible.nodes, trimmed) });
  }, [query, visible.nodes, store]);

  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setFullscreen(false);
        requestAnimationFrame(() => fullscreenButtonRef.current?.focus());
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [fullscreen]);

  const setFocus = useCallback(
    (id: number | null) => {
      if (id === null) {
        store.update({ focusedID: null, neighborIDs: new Set() });
        return;
      }
      store.update({ focusedID: id, neighborIDs: neighborSet(visibleRef.current.links, id) });
    },
    [store],
  );

  const handleFocusEnter = useCallback(
    (id: number) => {
      setFocus(id);
    },
    [setFocus],
  );

  const handleFocusLeave = useCallback(() => {
    const pinned = pinnedRef.current;
    setFocus(pinned);
  }, [setFocus]);

  const handleOpen = useCallback(
    (id: number) => {
      const node = mergedGraphRef.current.nodes.get(id);
      if (!node) return;
      if (coarsePointer && store.getSnapshot().focusedID !== id) {
        pinnedRef.current = id;
        setFocus(id);
        return;
      }
      pinnedRef.current = id;
      setFocus(id);
      onSelectRef.current({ id: node.id, typeID: node.typeID, name: node.name });
    },
    [coarsePointer, store, setFocus],
  );

  const handleToggle = useCallback(
    async (nodeID: number, direction: ExpandDirection) => {
      const key = `${nodeID}:${direction}` as ExpandKey;
      const currentExpanded = expandedRef.current;
      const currentGraph = mergedGraphRef.current;
      const expandKey = key;
      const withinCap = (candidate: ViewGraph, next: Set<string>) =>
        visibleSubgraph(candidate, next, rootNodeIDs(candidate)).nodes.size <= MAX_VISIBLE_NODES;
      const commitExpanded = (next: Set<string>) => {
        expandedRef.current = next;
        setExpanded(next);
      };
      const commitGraph = (merged: ViewGraph, next: Set<string>) => {
        mergedGraphRef.current = merged;
        expandedRef.current = next;
        setMergedGraph(merged);
        setExpanded(next);
      };

      if (currentExpanded.has(expandKey)) {
        const next = new Set(currentExpanded);
        next.delete(expandKey);
        commitExpanded(next);
        return;
      }
      const viaLinks = currentGraph.links.filter((link) => link.via === expandKey);
      const loadedNeighbors = new Set<number>();
      for (const link of viaLinks) {
        const other = link.from === nodeID ? link.to : link.from;
        if (other !== nodeID) loadedNeighbors.add(other);
      }
      const total = expandTotalsRef.current[expandKey];
      const hasRemainder = viaLinks.length > 0 && total !== undefined && loadedNeighbors.size < total;
      if (viaLinks.length > 0 && !hasRemainder) {
        const next = new Set(currentExpanded);
        next.add(expandKey);
        if (!withinCap(currentGraph, next)) {
          toast.error(tr('节点过多，请先折叠部分分支', 'Too many nodes; collapse a branch first'));
          return;
        }
        commitExpanded(next);
        return;
      }
      if (!expandNode) return;
      const gen = generation.current;
      const offset = viaLinks.length > 0 ? loadedNeighbors.size : 0;
      setExpanding((prev) => new Set(prev).add(expandKey));
      try {
        const knownIDs = [...visibleRef.current.visibleIDs, ...currentGraph.nodes.keys()]
          .filter((value, index, list) => list.indexOf(value) === index)
          .slice(0, 500);
        const raw = offset > 0
          ? await expandNode(nodeID, direction, knownIDs, offset)
          : await expandNode(nodeID, direction, knownIDs);
        if (gen !== generation.current) return;
        const incoming = toViewGraph(raw, models, expandKey);
        const latestGraph = mergedGraphRef.current;
        const merged = mergeGraphs(latestGraph, incoming);
        expandTotalsRef.current[expandKey] = raw.total ?? raw.nodes.length;
        const nextExpanded = new Set(expandedRef.current);
        nextExpanded.add(expandKey);
        if (!withinCap(merged, nextExpanded)) {
          toast.error(tr('节点过多，请先折叠部分分支', 'Too many nodes; collapse a branch first'));
          return;
        }
        commitGraph(merged, nextExpanded);
      } catch (error) {
        if (gen === generation.current) {
          toast.error(describeError(error, tr('展开失败，请重试', 'Could not expand; try again')));
        }
      } finally {
        setExpanding((prev) => {
          const next = new Set(prev);
          next.delete(expandKey);
          return next;
        });
      }
    },
    [expandNode, models, toast, tr],
  );

  const layoutNodes = useMemo<Node<ViewNodePayload>[]>(
    () =>
      [...visible.nodes.values()].map((node) => {
        const position = positions.get(node.id) ?? { x: 0, y: 0, width: NODE_WIDTH, height: NODE_HEIGHT };
        return {
          id: String(node.id),
          type: 'viewNode',
          position: { x: position.x, y: position.y },
          width: NODE_WIDTH,
          height: NODE_HEIGHT,
          draggable: true,
          selectable: false,
          data: {
            node,
            badges: {
              children: badgeFor(node.id, 'children', mergedGraph, expanded, expanding, visible.visibleIDs, Boolean(expandNode)),
              parents: badgeFor(node.id, 'parents', mergedGraph, expanded, expanding, visible.visibleIDs, Boolean(expandNode)),
            },
            onOpen: handleOpen,
            onToggle: handleToggle,
            onFocusEnter: handleFocusEnter,
            onFocusLeave: handleFocusLeave,
          },
        };
      }),
    [
      visible,
      positions,
      mergedGraph,
      expanded,
      expanding,
      expandNode,
      handleOpen,
      handleToggle,
      handleFocusEnter,
      handleFocusLeave,
    ],
  );

  useEffect(() => {
    setNodes(
      layoutNodes.map((node) => {
        const manual = draggedRef.current.get(Number(node.id));
        return manual ? { ...node, position: manual } : node;
      }),
    );
  }, [layoutNodes, layoutNonce]);

  const flowEdges = useMemo<Edge<ViewEdgePayload>[]>(() => {
    const byPair = new Map<string, ViewGraphLink[]>();
    for (const link of visible.links) {
      const pair = link.from <= link.to ? `${link.from}:${link.to}` : `${link.to}:${link.from}`;
      const list = byPair.get(pair) ?? [];
      list.push(link);
      byPair.set(pair, list);
    }
    return visible.links.map((link) => {
      const pair = [...(byPair.get(
        link.from <= link.to ? `${link.from}:${link.to}` : `${link.to}:${link.from}`,
      ) ?? [])].sort((left, right) => left.key.localeCompare(right.key));
      const index = pair.findIndex((item) => item.key === link.key);
      const offset = index - (pair.length - 1) / 2;
      const showLabel = pair.length <= 3 || index < 3;
      const [sourceSide, targetSide] = facingSides(positions.get(link.from), positions.get(link.to));
      const sourceName = visible.nodes.get(link.from)?.name ?? String(link.from);
      const targetName = visible.nodes.get(link.to)?.name ?? String(link.to);
      return {
        id: link.key,
        source: String(link.from),
        target: String(link.to),
        sourceHandle: `source-${sourceSide}`,
        targetHandle: `target-${targetSide}`,
        type: 'viewEdge',
        data: {
          label: link.relationName,
          color: link.relationColor,
          from: link.from,
          to: link.to,
          offset,
          showLabel,
        },
        style: { stroke: link.relationColor },
        markerEnd: { type: MarkerType.ArrowClosed, color: link.relationColor },
        ariaLabel: tr(
          `${link.relationName}（${sourceName} 到 ${targetName}）`,
          `${link.relationName} (${sourceName} to ${targetName})`,
        ),
      };
    });
  }, [visible, positions, tr]);

  const onNodesChange = useCallback((changes: NodeChange<Node<ViewNodePayload>>[]) => {
    for (const change of changes) {
      if (change.type === 'position' && change.position && change.id) {
        draggedRef.current.set(Number(change.id), change.position);
      }
    }
    setNodes((current) => applyNodeChanges(changes, current));
  }, []);

  const handlePaneClick = useCallback(() => {
    pinnedRef.current = null;
    setFocus(null);
  }, [setFocus]);

  const handleMove = useCallback((_event: unknown, viewport: { zoom: number }) => {
    const next = viewport.zoom >= ZOOM_LABEL_THRESHOLD;
    setZoomOk((current) => (current === next ? current : next));
  }, []);

  const clearSearch = useCallback(() => {
    setQuery('');
    store.update({ searchActive: false, searchMatches: new Set() });
  }, [store]);

  const searchMatches = matchNodes(visible.nodes, query);
  const firstMatch = [...searchMatches].sort((a, b) => a - b)[0];

  const handleSearchKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      clearSearch();
      return;
    }
    if (event.key === 'Enter' && firstMatch !== undefined) {
      event.preventDefault();
      const position = positions.get(firstMatch);
      if (position) {
        void flow.setCenter(position.x + NODE_WIDTH / 2, position.y + NODE_HEIGHT / 2, {
          zoom: 1,
          duration: 200,
        });
      }
    }
  };

  const resetFocus = useCallback(() => {
    pinnedRef.current = null;
    setFocus(null);
    clearSearch();
  }, [setFocus, clearSearch]);

  const handleExport = useCallback(async () => {
    const element = containerRef.current;
    if (!element) return;
    setExporting(true);
    try {
      await downloadTopologyPng(element, 'cmdb-topology-view.png');
    } catch {
      toast.error(tr('导出失败', 'Export failed'));
    } finally {
      setExporting(false);
    }
  }, [toast, tr]);

  if (tooManyNodes) {
    return (
      <div
        ref={containerRef}
        data-testid="topology-canvas"
        className="cmdb-view-topology relative flex h-full min-h-[360px] w-full items-center justify-center p-6"
      >
        <div
          role="alert"
          className="max-w-xl rounded-md border border-amber-500/40 bg-amber-500/5 px-4 py-3 text-xs text-amber-700 dark:text-amber-300"
        >
          {tr(
            `当前视图可见节点超过 ${MAX_VISIBLE_NODES} 个（${visible.nodes.size} 个），请缩小根实例查询、减少路径层级或折叠分支。`,
            `This view shows more than ${MAX_VISIBLE_NODES} nodes (${visible.nodes.size}). Narrow the root query, shorten the path, or collapse a branch.`,
          )}
        </div>
      </div>
    );
  }

  return (
    <CanvasStateContext.Provider value={store}>
      <div
        ref={containerRef}
        data-testid="topology-canvas"
        data-fullscreen={fullscreen ? 'true' : 'false'}
        className={cn(
          'cmdb-view-topology relative h-full min-h-[360px] w-full overflow-hidden',
          fullscreen && 'is-fullscreen',
          exporting && 'is-exporting',
        )}
      >
        <div className="pointer-events-none absolute inset-x-3 top-3 z-20 flex flex-wrap items-start justify-between gap-2">
          <div className="cmdb-view-topology-toolbar pointer-events-auto flex max-w-full flex-wrap items-center gap-1 rounded-full border border-border bg-card p-1 shadow-sm">
            <div className="flex items-center gap-0.5" role="group" aria-label={tr('布局方式', 'Layout')}>
              <Button
                variant="plain"
                size="sm"
                type="button"
                aria-pressed={layoutMode === 'layered'}
                aria-label={tr('分层泳道', 'Swimlanes')}
                title={tr('分层泳道', 'Swimlanes')}
                onClick={() => setLayoutMode('layered')}
                className={cn(
                  'inline-flex h-7 items-center gap-1 rounded-full px-2 text-[11px]',
                  layoutMode === 'layered' ? 'bg-card-soft font-medium text-text' : 'text-text-muted hover:text-text',
                )}
              >
                <Layers size={12} aria-hidden="true" />
                <span className="hidden sm:inline">{tr('分层泳道', 'Swimlanes')}</span>
              </Button>
              <Button
                variant="plain"
                size="sm"
                type="button"
                aria-pressed={layoutMode === 'tree'}
                aria-label={tr('层次树', 'Tree')}
                title={tr('层次树', 'Tree')}
                onClick={() => setLayoutMode('tree')}
                className={cn(
                  'inline-flex h-7 items-center gap-1 rounded-full px-2 text-[11px]',
                  layoutMode === 'tree' ? 'bg-card-soft font-medium text-text' : 'text-text-muted hover:text-text',
                )}
              >
                <ListTree size={12} aria-hidden="true" />
                <span className="hidden sm:inline">{tr('层次树', 'Tree')}</span>
              </Button>
            </div>
            <label className="flex items-center gap-1 rounded-full border border-border/70 bg-card px-2 py-1 text-text-muted">
              <Search size={12} aria-hidden="true" />
              <input
                type="search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                onKeyDown={handleSearchKeyDown}
                placeholder={tr('搜索节点…', 'Search nodes…')}
                aria-label={tr('搜索节点', 'Search nodes')}
                className="w-24 bg-transparent text-[11px] text-text outline-none placeholder:text-text-faint sm:w-32"
              />
              {query && (
                <button
                  type="button"
                  aria-label={tr('清除搜索', 'Clear search')}
                  title={tr('清除搜索', 'Clear search')}
                  onClick={clearSearch}
                  className="inline-flex size-4 items-center justify-center rounded text-text-faint hover:text-text"
                >
                  <X size={11} aria-hidden="true" />
                </button>
              )}
            </label>
            {query.trim() && (
              <span
                data-testid="topology-search-status"
                role="status"
                className="px-1 text-[11px] text-text-muted"
              >
                {searchMatches.size > 0
                  ? tr(`匹配 ${searchMatches.size} 个节点`, `${searchMatches.size} matching nodes`)
                  : tr('没有匹配的节点', 'No matching nodes')}
              </span>
            )}
          </div>
          <div className="cmdb-view-topology-toolbar pointer-events-auto flex flex-wrap items-center justify-end gap-0.5 rounded-full border border-border bg-card p-1 shadow-sm">
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('居中', 'Fit view')}
              title={tr('居中', 'Fit view')}
              onClick={() => void flow.fitView({ padding: 0.18, duration: 200 })}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <Crosshair size={13} aria-hidden="true" />
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('放大', 'Zoom in')}
              title={tr('放大', 'Zoom in')}
              onClick={() => void flow.zoomIn()}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <ZoomIn size={13} aria-hidden="true" />
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('缩小', 'Zoom out')}
              title={tr('缩小', 'Zoom out')}
              onClick={() => void flow.zoomOut()}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <ZoomOut size={13} aria-hidden="true" />
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('重新布局', 'Reset layout')}
              title={tr('重新布局', 'Reset layout')}
              onClick={() => {
                draggedRef.current = new Map();
                setLayoutNonce((value) => value + 1);
              }}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <RefreshCw size={13} aria-hidden="true" />
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('重置聚焦', 'Reset focus')}
              title={tr('重置聚焦', 'Reset focus')}
              onClick={resetFocus}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <RotateCcw size={13} aria-hidden="true" />
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={labelsOff ? tr('显示标签', 'Show labels') : tr('隐藏标签', 'Hide labels')}
              title={labelsOff ? tr('显示标签', 'Show labels') : tr('隐藏标签', 'Hide labels')}
              aria-pressed={labelsOff}
              onClick={() => setLabelsOff((value) => !value)}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              {labelsOff ? <Eye size={13} aria-hidden="true" /> : <EyeOff size={13} aria-hidden="true" />}
            </Button>
            <Button
              ref={fullscreenButtonRef}
              variant="plain"
              size="sm"
              type="button"
              aria-label={fullscreen ? tr('关闭全屏', 'Close fullscreen') : tr('全屏', 'Fullscreen')}
              title={fullscreen ? tr('关闭全屏', 'Close fullscreen') : tr('全屏', 'Fullscreen')}
              onClick={() => setFullscreen((value) => !value)}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              {fullscreen ? <X size={13} aria-hidden="true" /> : <Maximize2 size={13} aria-hidden="true" />}
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('导出图片', 'Export image')}
              title={tr('导出图片', 'Export image')}
              disabled={exporting}
              onClick={() => void handleExport()}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              {exporting ? (
                <Loader2 size={13} className="animate-spin" aria-hidden="true" />
              ) : (
                <Download size={13} aria-hidden="true" />
              )}
            </Button>
            <Button
              variant="plain"
              size="sm"
              type="button"
              aria-label={tr('迷你地图', 'Minimap')}
              title={tr('迷你地图', 'Minimap')}
              aria-pressed={showMinimap}
              onClick={() => setShowMinimap((value) => !value)}
              className="inline-flex size-7 items-center justify-center p-0"
            >
              <MapIcon size={13} aria-hidden="true" />
            </Button>
          </div>
        </div>

        {mergedGraph.truncated && (
          <div
            role="status"
            data-testid="topology-truncated"
            className="pointer-events-none absolute left-1/2 top-14 z-20 -translate-x-1/2 rounded-full border border-amber-500/40 bg-card/95 px-3 py-1 text-[11px] text-amber-700 shadow-sm dark:text-amber-300"
          >
            {tr('部分邻居未显示（超过单次上限）', 'Some neighbors are hidden (over the limit)')}
          </div>
        )}

        <div className="h-full pt-24 sm:pt-14">
          <ReactFlow
            nodes={nodes}
            edges={flowEdges}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodesChange={onNodesChange}
            onPaneClick={handlePaneClick}
            onMove={handleMove}
            nodesDraggable
            nodesConnectable={false}
            elementsSelectable={false}
            proOptions={{ hideAttribution: true }}
            fitView
            fitViewOptions={{ padding: 0.18, maxZoom: 1.2 }}
            minZoom={0.15}
            maxZoom={2.5}
          >
            <Background variant={BackgroundVariant.Dots} gap={20} />
            {showMinimap && (
              <MiniMap
                pannable
                zoomable
                style={{ width: 130, height: 80 }}
                nodeColor={(node) => {
                  const payload = node.data as ViewNodePayload | undefined;
                  return payload?.node ? layerColor(payload.node.layer) : '#94a3b8';
                }}
              />
            )}
          </ReactFlow>
        </div>
      </div>
    </CanvasStateContext.Provider>
  );
}
