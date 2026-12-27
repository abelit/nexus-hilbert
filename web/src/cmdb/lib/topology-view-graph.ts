import dagre from '@dagrejs/dagre';

import type { TopologyGraph } from '../api/topology';
import { normalizeLayer, sortLayerKeys, type LayerKey } from './ci-layers';

// The instance topology's graph model, with no React in it.
//
// The server returns one initial subgraph (depth=1) and one-hop expansions.
// This module merges them, decides which branches are visible for the current
// expansion keys, and lays out only the visible subgraph. Selection, focus,
// search and dragging never call back into the layout functions.

export const NODE_WIDTH = 176;
export const NODE_HEIGHT = 52;
export const MAX_VISIBLE_NODES = 1200;
export const MAX_LAYERED_ROWS = 24;

export type ExpandDirection = 'children' | 'parents';
export type ExpandKey = `${number}:${ExpandDirection}`;

export type ModelLookup = {
  name: string;
  alias?: string;
  icon?: string;
  layer?: string;
};
export type ModelSource = ReadonlyMap<number, ModelLookup> | Record<number, ModelLookup>;

export type ViewGraphNode = {
  id: number;
  typeID: number;
  name: string;
  modelName: string;
  modelAlias: string;
  icon: string;
  layer: LayerKey;
  expand?: { children?: number; parents?: number };
};

export type ViewGraphLink = {
  key: string;
  from: number;
  to: number;
  relationTypeID: number;
  relationName: string;
  relationColor: string;
  /** The expansion key that introduced this link; null for the initial graph. */
  via: ExpandKey | null;
};

export type ViewGraph = {
  nodes: Map<number, ViewGraphNode>;
  links: ViewGraphLink[];
  rootIDs: number[];
  truncated: boolean;
};

export type LayoutPosition = { x: number; y: number; width: number; height: number };
export type LayoutMode = 'layered' | 'tree';

export const RELATION_FALLBACK_COLOR = '#94a3b8';

function lookupModel(models: ModelSource, typeID: number): ModelLookup | undefined {
  if (models instanceof Map) return models.get(typeID);
  return (models as Record<number, ModelLookup>)[typeID];
}

export function rootNodeIDs(graph: Pick<ViewGraph, 'nodes' | 'links' | 'rootIDs'>): number[] {
  if (graph.rootIDs.length > 0) return graph.rootIDs;
  const incoming = new Set<number>();
  for (const link of graph.links) incoming.add(link.to);
  const roots = [...graph.nodes.keys()].filter((id) => !incoming.has(id)).sort((a, b) => a - b);
  if (roots.length > 0) return roots;
  return [...graph.nodes.keys()].sort((a, b) => a - b).slice(0, 1);
}

function linkKey(from: number, to: number, relationTypeID: number): string {
  const min = Math.min(from, to);
  const max = Math.max(from, to);
  return `${min}:${max}:${relationTypeID}`;
}

export function toViewGraph(
  raw: TopologyGraph,
  models: ModelSource,
  via: ExpandKey | null,
): ViewGraph {
  const nodes = new Map<number, ViewGraphNode>();
  for (const rawNode of raw.nodes) {
    const model = lookupModel(models, rawNode.type_id);
    const fallback = `#${rawNode.type_id}`;
    nodes.set(rawNode.id, {
      id: rawNode.id,
      typeID: rawNode.type_id,
      name: rawNode.name,
      modelName: model?.name ?? fallback,
      modelAlias: model?.alias || model?.name || fallback,
      icon: raw.type2meta?.[String(rawNode.type_id)] || model?.icon || '',
      layer: normalizeLayer(model?.layer),
      ...(rawNode.expand ? { expand: rawNode.expand } : {}),
    });
  }
  const links: ViewGraphLink[] = [];
  const seen = new Set<string>();
  for (const rawLink of raw.links) {
    const relationTypeID = rawLink.relation_type_id ?? 0;
    const key = linkKey(rawLink.from, rawLink.to, relationTypeID);
    if (seen.has(key)) continue;
    seen.add(key);
    const meta = raw.relation_types?.[String(relationTypeID)];
    links.push({
      key,
      from: rawLink.from,
      to: rawLink.to,
      relationTypeID,
      relationName: meta?.name ?? '',
      relationColor: meta?.color || RELATION_FALLBACK_COLOR,
      via,
    });
  }
  return {
    nodes,
    links,
    rootIDs: raw.root_ids ?? [],
    truncated: raw.truncated ?? false,
  };
}

/** Merge an expansion response into the graph the operator already sees. */
export function mergeGraphs(current: ViewGraph, incoming: ViewGraph): ViewGraph {
  const nodes = new Map(current.nodes);
  for (const [id, node] of incoming.nodes) {
    const existing = nodes.get(id);
    if (!existing) {
      nodes.set(id, node);
      continue;
    }
    nodes.set(id, {
      ...existing,
      ...node,
      // An expansion response carries the fresh next-hop counts; its absence
      // means there is nothing further to load from this node.
      expand: node.expand,
    });
  }
  const links = new Map<string, ViewGraphLink>();
  for (const link of current.links) links.set(link.key, link);
  for (const link of incoming.links) {
    const existing = links.get(link.key);
    // Keep the initial link (via null) so it stays visible without expansion;
    // a later expansion may only introduce the same pair for the first time.
    if (!existing || (existing.via !== null && link.via === null)) {
      links.set(link.key, link);
    } else if (existing.via !== null && existing.via === link.via) {
      links.set(link.key, { ...existing, ...link });
    }
  }
  return {
    nodes,
    links: [...links.values()],
    rootIDs: current.rootIDs.length > 0 ? current.rootIDs : incoming.rootIDs,
    truncated: current.truncated || incoming.truncated,
  };
}

export function linkVisible(link: ViewGraphLink, expanded: ReadonlySet<string>): boolean {
  return link.via === null || expanded.has(link.via);
}

export function visibleSubgraph(
  graph: ViewGraph,
  expanded: ReadonlySet<string>,
  rootIDs: number[],
): { nodes: Map<number, ViewGraphNode>; links: ViewGraphLink[]; visibleIDs: Set<number> } {
  const allowedLinks = graph.links.filter((link) => linkVisible(link, expanded));
  const adjacency = new Map<number, number[]>();
  for (const link of allowedLinks) {
    if (!graph.nodes.has(link.from) || !graph.nodes.has(link.to)) continue;
    const from = adjacency.get(link.from) ?? [];
    from.push(link.to);
    adjacency.set(link.from, from);
    const to = adjacency.get(link.to) ?? [];
    to.push(link.from);
    adjacency.set(link.to, to);
  }
  const visibleIDs = new Set<number>();
  const queue: number[] = [];
  const seeds = rootIDs.length > 0 ? rootIDs : rootNodeIDs(graph);
  for (const id of seeds) {
    if (graph.nodes.has(id) && !visibleIDs.has(id)) {
      visibleIDs.add(id);
      queue.push(id);
    }
  }
  while (queue.length > 0) {
    const id = queue.shift()!;
    for (const next of adjacency.get(id) ?? []) {
      if (visibleIDs.has(next)) continue;
      visibleIDs.add(next);
      queue.push(next);
    }
  }
  const nodes = new Map<number, ViewGraphNode>();
  for (const id of visibleIDs) {
    const node = graph.nodes.get(id);
    if (node) nodes.set(id, node);
  }
  const links = allowedLinks.filter((link) => visibleIDs.has(link.from) && visibleIDs.has(link.to));
  return { nodes, links, visibleIDs };
}

export function neighborSet(links: ViewGraphLink[], nodeID: number): Set<number> {
  const out = new Set<number>([nodeID]);
  for (const link of links) {
    if (link.from === nodeID) out.add(link.to);
    else if (link.to === nodeID) out.add(link.from);
  }
  return out;
}

export function matchNodes(nodes: Map<number, ViewGraphNode>, query: string): Set<number> {
  const needle = query.trim().toLowerCase();
  const out = new Set<number>();
  if (!needle) return out;
  for (const node of nodes.values()) {
    const haystack = `${node.name} ${node.modelAlias} ${node.modelName}`.toLowerCase();
    if (haystack.includes(needle)) out.add(node.id);
  }
  return out;
}

/** Counts of loaded links introduced by each expansion key, for re-opening a collapsed branch. */
export function loadedExpansionCounts(
  graph: ViewGraph,
  nodeID: number,
  direction: ExpandDirection,
  visibleIDs: Set<number>,
): number {
  const key = `${nodeID}:${direction}`;
  const seen = new Set<number>();
  for (const link of graph.links) {
    if (link.via !== key) continue;
    const other = link.from === nodeID ? link.to : link.from;
    if (other !== nodeID && !visibleIDs.has(other)) seen.add(other);
  }
  return seen.size;
}

/** One column per architectural layer, roots first, ordered by neighbor barycenter. */
export function layoutLayeredGraph(
  nodes: ViewGraphNode[],
  links: ViewGraphLink[],
  rootIDs: number[] = [],
): Map<number, LayoutPosition> {
  const roots = new Set(rootIDs);
  const groups = new Map<LayerKey, ViewGraphNode[]>();
  for (const node of nodes) {
    const layer = normalizeLayer(node.layer);
    const list = groups.get(layer);
    if (list) list.push(node);
    else groups.set(layer, [node]);
  }
  const layers = sortLayerKeys(groups.keys());
  const columns = new Map<LayerKey, ViewGraphNode[]>();
  const index = new Map<number, number>();
  const compareName = (left: ViewGraphNode, right: ViewGraphNode) =>
    left.modelAlias.localeCompare(right.modelAlias) ||
    left.name.localeCompare(right.name) ||
    left.id - right.id;
  for (const layer of layers) {
    const list = [...(groups.get(layer) ?? [])].sort((left, right) => {
      const rootDelta = Number(roots.has(right.id)) - Number(roots.has(left.id));
      return rootDelta !== 0 ? rootDelta : compareName(left, right);
    });
    columns.set(layer, list);
    list.forEach((node, i) => index.set(node.id, i));
  }
  const neighbors = new Map<number, number[]>();
  for (const link of links) {
    const a = neighbors.get(link.from) ?? [];
    a.push(link.to);
    neighbors.set(link.from, a);
    const b = neighbors.get(link.to) ?? [];
    b.push(link.from);
    neighbors.set(link.to, b);
  }
  for (let pass = 0; pass < 2; pass += 1) {
    for (const layer of layers) {
      const list = columns.get(layer)!;
      const barycenter = new Map<number, number>();
      for (const node of list) {
        const peers = (neighbors.get(node.id) ?? [])
          .map((id) => index.get(id))
          .filter((value): value is number => value !== undefined);
        if (peers.length > 0) {
          barycenter.set(node.id, peers.reduce((sum, value) => sum + value, 0) / peers.length);
        }
      }
      list.sort((left, right) => {
        const rootDelta = Number(roots.has(right.id)) - Number(roots.has(left.id));
        if (rootDelta !== 0) return rootDelta;
        const leftBary = barycenter.get(left.id);
        const rightBary = barycenter.get(right.id);
        if (leftBary !== undefined && rightBary !== undefined && leftBary !== rightBary) {
          return leftBary - rightBary;
        }
        return compareName(left, right);
      });
      list.forEach((node, i) => index.set(node.id, i));
    }
  }
  const positions = new Map<number, LayoutPosition>();
  let x = 0;
  const rowGap = 36;
  const columnGap = 76;
  for (const layer of layers) {
    const list = columns.get(layer) ?? [];
    // A layer with hundreds of instances wraps into several adjacent
    // sub-columns so fit-view stays at a readable zoom instead of one tower
    // thousands of pixels tall.
    for (let start = 0; start < list.length; start += MAX_LAYERED_ROWS) {
      const chunk = list.slice(start, start + MAX_LAYERED_ROWS);
      chunk.forEach((node, row) => {
        positions.set(node.id, {
          x,
          y: row * (NODE_HEIGHT + rowGap),
          width: NODE_WIDTH,
          height: NODE_HEIGHT,
        });
      });
      x += NODE_WIDTH + columnGap;
    }
  }
  return positions;
}

/** Left-to-right dagre layout for the hierarchical view. */
export function layoutTreeGraph(
  nodes: ViewGraphNode[],
  links: ViewGraphLink[],
): Map<number, LayoutPosition> {
  const graph = new dagre.graphlib.Graph();
  graph.setDefaultEdgeLabel(() => ({}));
  graph.setGraph({ rankdir: 'LR', nodesep: 44, ranksep: 110, marginx: 40, marginy: 40 });
  const known = new Set(nodes.map((node) => node.id));
  for (const node of nodes) {
    graph.setNode(String(node.id), { width: NODE_WIDTH, height: NODE_HEIGHT });
  }
  const seenEdges = new Set<string>();
  for (const link of links) {
    if (!known.has(link.from) || !known.has(link.to) || link.from === link.to) continue;
    const key = `${link.from}->${link.to}`;
    if (seenEdges.has(key)) continue;
    seenEdges.add(key);
    graph.setEdge(String(link.from), String(link.to));
  }
  dagre.layout(graph);
  const positions = new Map<number, LayoutPosition>();
  nodes.forEach((node, i) => {
    const pos = graph.node(String(node.id));
    positions.set(node.id, {
      x: (pos?.x ?? 40 + (i % 8) * (NODE_WIDTH + 76)) - NODE_WIDTH / 2,
      y: (pos?.y ?? 40 + Math.floor(i / 8) * (NODE_HEIGHT + 44)) - NODE_HEIGHT / 2,
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
    });
  });
  return positions;
}

export function layoutGraph(
  nodes: ViewGraphNode[],
  links: ViewGraphLink[],
  rootIDs: number[],
  mode: LayoutMode,
): Map<number, LayoutPosition> {
  return mode === 'tree'
    ? layoutTreeGraph(nodes, links)
    : layoutLayeredGraph(nodes, links, rootIDs);
}
