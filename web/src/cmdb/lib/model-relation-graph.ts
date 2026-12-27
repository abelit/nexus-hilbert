import type { CIType, ModelRelation } from '../api/citype';
import type { TypePair } from '../api/preferences';
import { normalizeLayer, sortLayerKeys, type LayerKey } from './ci-layers';

// The model-relation canvas behind 关系视图.
//
// CANTOR'S SERVICE-TREE PAGE IS THE REFERENCE: model types are the nodes, the
// relations between them are the edges, and a saved definition highlights the
// chain it walks. The layouts and the chain helper are kept pure so the page can
// switch between them without rebuilding the React Flow data by hand.
//
// THE GRAPH IS NOT ALWAYS A TREE. Relations may form cycles, a model may have
// several parents, and the estate usually has more than one connected island.
// Every layout therefore starts from a breadth-first spanning forest and packs
// the islands into rows, instead of assuming one root can reach everything.

export type ModelGraphNode = {
  id: number;
  label: string;
  icon?: string;
  /** Architectural layer from the unified AIOps atlas (U when unclassified). */
  layer: LayerKey;
  /** BFS depth from the graph root; used for non-layered node colours and rings. */
  level: number;
};

export type ModelGraphLink = {
  /** Stable id: from:to:relationTypeID so parallel relation types stay distinct. */
  id: string;
  from: number;
  to: number;
  relationTypeID: number;
  /** The display label: relation type name. */
  label: string;
  /** cantor's constraint code, kept so the label can be rebuilt or styled. */
  constraint?: string;
  /** Relation type colour; the fallback is only used when the type has none. */
  color: string;
};

export type ModelGraph = {
  nodes: ModelGraphNode[];
  links: ModelGraphLink[];
  parentsOf: Map<number, Set<number>>;
  childrenOf: Map<number, Set<number>>;
  rootID: number | null;
};

export type Position = { x: number; y: number };
export type LayoutMode = 'tree' | 'radial' | 'concentric' | 'mindmap' | 'layered';

/** Kept here so the layout and the React Flow node cannot drift apart. */
export const MODEL_NODE_WIDTH = 160;
export const MODEL_NODE_HEIGHT = 44;
export const MODEL_LAYER_COLUMN_GAP = 52;
export const MODEL_LAYER_ROW_GAP = 28;
export const MODEL_LAYER_BAND_GAP = 16;
export const MODEL_LAYER_BAND_PADDING_X = 24;
export const MODEL_LAYER_BAND_TOP = 40;
export const MODEL_LAYER_BAND_BOTTOM = 22;
export const MODEL_LAYER_SIDE_GAP = 28;
export const MODEL_LAYER_SIDE_NODE_GAP = 24;
export const MODEL_LAYER_MAX_PER_ROW = 5;
export const MODEL_RELATION_FALLBACK_COLOR = '#94a3b8';
export const MODEL_LAYER_SIDE_CODES: ReadonlySet<string> = new Set(['G', 'O']);

/** A routed layered edge: absolute points plus the handles it leaves/enters. */
export type LayeredEdgeRoute = {
  points: Position[];
  label: Position;
  sourceHandle: string;
  targetHandle: string;
};

/** Background swimlane drawn behind the cards in layered mode. */
export type LayeredLane = {
  key: string;
  layerKeys: LayerKey[];
  x: number;
  y: number;
  width: number;
  height: number;
};

const H_GAP = 250;
const V_GAP = 80;
const RING_STEP = 230;
const MIN_ARC = 200;
const COMPONENT_GAP = 160;

function addToMap(map: Map<number, Set<number>>, id: number, other: number): void {
  let set = map.get(id);
  if (!set) {
    set = new Set();
    map.set(id, set);
  }
  set.add(other);
}

/** Builds the type-level canvas from the model relations. */
export function buildModelGraph(models: CIType[], relations: ModelRelation[]): ModelGraph {
  const byID = new Map(models.map((model) => [model.id, model]));
  const nodes = new Map<number, ModelGraphNode>();
  const parentsOf = new Map<number, Set<number>>();
  const childrenOf = new Map<number, Set<number>>();
  const links = new Map<string, ModelGraphLink>();

  const ensureNode = (id: number, fallback?: CIType): void => {
    if (nodes.has(id)) return;
    const model = byID.get(id) ?? fallback;
    nodes.set(id, {
      id,
      label: model?.alias || model?.name || `#${id}`,
      icon: model?.icon,
      layer: normalizeLayer(model?.layer),
      level: 0,
    });
  };

  for (const relation of relations) {
    const parent = relation.parent.type;
    const child = relation.child.type;
    ensureNode(parent.id, parent);
    ensureNode(child.id, child);
    if (parent.id === child.id) continue;
    addToMap(parentsOf, child.id, parent.id);
    addToMap(childrenOf, parent.id, child.id);
    const relationTypeID = relation.parent.relation_type?.id ?? relation.parent.ctr_id;
    const key = `${parent.id}:${child.id}:${relationTypeID}`;
    if (!links.has(key)) {
      const color = (relation.parent.relation_type?.color ?? '').trim();
      links.set(key, {
        id: key,
        from: parent.id,
        to: child.id,
        relationTypeID,
        label: relation.parent.relation_type?.name ?? '',
        constraint: relation.parent.constraint,
        color: color || MODEL_RELATION_FALLBACK_COLOR,
      });
    }
  }

  const unordered = [...nodes.values()].sort((left, right) => left.label.localeCompare(right.label));
  const rootID = pickRoot(unordered, parentsOf, childrenOf);
  const graph: ModelGraph = {
    nodes: unordered,
    links: [...links.values()],
    parentsOf,
    childrenOf,
    rootID,
  };

  // A node's colour should describe its depth in its own island, not how far
  // it happens to be from the largest island's root. Isolated models therefore
  // read as roots instead of all sharing the deepest colour.
  const levels = new Map<number, number>();
  for (const component of prepareComponents(graph)) {
    for (const [id, depth] of component.depth) levels.set(id, depth);
  }
  for (const node of unordered) node.level = levels.get(node.id) ?? 0;

  return graph;
}

function pickRoot(
  nodes: ModelGraphNode[],
  parentsOf: Map<number, Set<number>>,
  childrenOf: Map<number, Set<number>>,
): number | null {
  if (nodes.length === 0) return null;
  const roots = nodes.filter((node) => (parentsOf.get(node.id)?.size ?? 0) === 0);
  const candidates = roots.length > 0 ? roots : nodes;
  return [...candidates].sort((left, right) => {
    const byChildren = (childrenOf.get(right.id)?.size ?? 0) - (childrenOf.get(left.id)?.size ?? 0);
    if (byChildren !== 0) return byChildren;
    return left.label.localeCompare(right.label);
  })[0]?.id ?? null;
}

type PreparedComponent = {
  ids: number[];
  root: number;
  depth: Map<number, number>;
  layers: number[][];
  children: Map<number, number[]>;
  order: number[];
  leafCount: Map<number, number>;
};

/**
 * Splits the graph into connected components and gives each one a BFS tree.
 *
 * The BFS tree is only a layout scaffold: every original relation is still
 * drawn. Using a tree here is what lets the radial and mind-map layouts place a
 * node in its parent's angular wedge instead of scattering siblings by id.
 */
function prepareComponents(graph: ModelGraph, preferredRoot?: number | null): PreparedComponent[] {
  const nodeIDs = graph.nodes.map((node) => node.id);
  if (nodeIDs.length === 0) return [];
  const byID = new Map(graph.nodes.map((node) => [node.id, node]));
  const neighbours = new Map<number, number[]>();
  for (const id of nodeIDs) neighbours.set(id, []);
  for (const link of graph.links) {
    neighbours.get(link.from)?.push(link.to);
    neighbours.get(link.to)?.push(link.from);
  }
  for (const list of neighbours.values()) {
    list.sort((left, right) => {
      const byLabel = (byID.get(left)?.label ?? '').localeCompare(byID.get(right)?.label ?? '');
      return byLabel !== 0 ? byLabel : left - right;
    });
  }

  const seen = new Set<number>();
  const components: number[][] = [];
  for (const id of nodeIDs) {
    if (seen.has(id)) continue;
    const queue = [id];
    seen.add(id);
    const ids: number[] = [];
    while (queue.length > 0) {
      const current = queue.shift()!;
      ids.push(current);
      for (const next of neighbours.get(current) ?? []) {
        if (seen.has(next)) continue;
        seen.add(next);
        queue.push(next);
      }
    }
    components.push(ids);
  }

  const prepared: PreparedComponent[] = [];
  for (const ids of components) {
    const usePreferred = preferredRoot != null && ids.includes(preferredRoot);
    const candidates = ids.filter((id) => (graph.parentsOf.get(id)?.size ?? 0) === 0);
    const pool = candidates.length > 0 ? candidates : ids;
    const root = usePreferred
      ? preferredRoot
      : [...pool].sort((left, right) => {
          const byChildren = (graph.childrenOf.get(right)?.size ?? 0) - (graph.childrenOf.get(left)?.size ?? 0);
          if (byChildren !== 0) return byChildren;
          return (byID.get(left)?.label ?? '').localeCompare(byID.get(right)?.label ?? '');
        })[0];
    if (root == null) continue;

    const depth = new Map<number, number>([[root, 0]]);
    const children = new Map<number, number[]>();
    const order: number[] = [root];
    const queue = [root];
    while (queue.length > 0) {
      const current = queue.shift()!;
      const level = (depth.get(current) ?? 0) + 1;
      for (const next of neighbours.get(current) ?? []) {
        if (depth.has(next)) continue;
        depth.set(next, level);
        order.push(next);
        const list = children.get(current);
        if (list) list.push(next);
        else children.set(current, [next]);
        queue.push(next);
      }
    }

    const layers: number[][] = [];
    for (const id of order) {
      const level = depth.get(id) ?? 0;
      if (!layers[level]) layers[level] = [];
      layers[level].push(id);
    }

    const leafCount = new Map<number, number>();
    const countLeaves = (id: number): number => {
      const known = leafCount.get(id);
      if (known != null) return known;
      const kids = children.get(id) ?? [];
      const count = kids.length === 0 ? 1 : kids.reduce((sum, child) => sum + countLeaves(child), 0);
      leafCount.set(id, count);
      return count;
    };
    countLeaves(root);
    for (const id of order) countLeaves(id);

    prepared.push({ ids, root, depth, layers, children, order, leafCount });
  }

  prepared.sort((left, right) => {
    if (left.ids.length !== right.ids.length) return right.ids.length - left.ids.length;
    return (byID.get(left.root)?.label ?? '').localeCompare(byID.get(right.root)?.label ?? '');
  });
  return prepared;
}

type PositionedComponent = {
  positions: Map<number, Position>;
  minX: number;
  minY: number;
  width: number;
  height: number;
};

function measure(positions: Map<number, Position>): PositionedComponent {
  let minX = Number.POSITIVE_INFINITY;
  let minY = Number.POSITIVE_INFINITY;
  let maxX = Number.NEGATIVE_INFINITY;
  let maxY = Number.NEGATIVE_INFINITY;
  for (const position of positions.values()) {
    minX = Math.min(minX, position.x);
    minY = Math.min(minY, position.y);
    maxX = Math.max(maxX, position.x + MODEL_NODE_WIDTH);
    maxY = Math.max(maxY, position.y + MODEL_NODE_HEIGHT);
  }
  if (!Number.isFinite(minX)) {
    return { positions, minX: 0, minY: 0, width: 0, height: 0 };
  }
  return {
    positions,
    minX,
    minY,
    width: maxX - minX,
    height: maxY - minY,
  };
}

/**
 * Packs islands into readable rows instead of one very tall column.
 *
 * The target width is close to a square of the total area: a wide estate uses
 * the canvas, a few small islands do not leave a long empty strip beside them.
 */
function packComponents(components: Map<number, Position>[]): Map<number, Position> {
  const items = components.map(measure).filter((item) => item.width > 0 || item.height > 0);
  if (items.length === 0) return new Map();
  if (items.length === 1) {
    const only = items[0];
    const out = new Map<number, Position>();
    for (const [id, position] of only.positions) {
      out.set(id, { x: position.x - only.minX, y: position.y - only.minY });
    }
    return out;
  }

  const totalArea = items.reduce((sum, item) => sum + (item.width + COMPONENT_GAP) * (item.height + COMPONENT_GAP), 0);
  const widest = items.reduce((max, item) => Math.max(max, item.width), 0);
  const targetWidth = Math.max(widest, Math.sqrt(totalArea) * 1.45);
  const ordered = [...items].sort((left, right) => {
    const byArea = right.width * right.height - left.width * left.height;
    if (byArea !== 0) return byArea;
    return right.width - left.width || right.height - left.height;
  });

  const out = new Map<number, Position>();
  let x = 0;
  let y = 0;
  let rowHeight = 0;
  for (const item of ordered) {
    if (x > 0 && x + item.width > targetWidth) {
      x = 0;
      y += rowHeight + COMPONENT_GAP;
      rowHeight = 0;
    }
    const dx = x - item.minX;
    const dy = y - item.minY;
    for (const [id, position] of item.positions) {
      out.set(id, { x: position.x + dx, y: position.y + dy });
    }
    x += item.width + COMPONENT_GAP;
    rowHeight = Math.max(rowHeight, item.height);
  }
  return out;
}

function gridLayout(nodeIDs: number[]): Map<number, Position> {
  const out = new Map<number, Position>();
  const columns = Math.ceil(Math.sqrt(Math.max(nodeIDs.length, 1)));
  nodeIDs.forEach((id, index) => {
    out.set(id, {
      x: (index % columns) * H_GAP,
      y: Math.floor(index / columns) * V_GAP,
    });
  });
  return out;
}

/**
 * Left-to-right layered tree.
 *
 * Children are laid out as contiguous leaves and a parent is centred over its
 * first and last child. That is the difference between a tree that reads as a
 * hierarchy and one where every parent floats above an arbitrary midpoint.
 */
function treeLayout(graph: ModelGraph, preferredRoot?: number | null): Map<number, Position> {
  const prepared = prepareComponents(graph, preferredRoot);
  if (prepared.length === 0) return gridLayout(graph.nodes.map((node) => node.id));

  const components: Map<number, Position>[] = [];
  for (const component of prepared) {
    const positions = new Map<number, Position>();
    let cursor = 0;
    const place = (id: number): number => {
      const kids = component.children.get(id) ?? [];
      let y: number;
      if (kids.length === 0) {
        y = cursor;
        cursor += V_GAP;
      } else {
        const childYs = kids.map((child) => place(child));
        y = (childYs[0] + childYs[childYs.length - 1]) / 2;
      }
      positions.set(id, {
        x: (component.depth.get(id) ?? 0) * H_GAP,
        y,
      });
      return y;
    };
    place(component.root);
    components.push(positions);
  }
  return packComponents(components);
}

function ringRadii(layers: number[][], span: number): Map<number, number> {
  const radii = new Map<number, number>([[0, 0]]);
  let previous = 0;
  for (let depth = 1; depth < layers.length; depth += 1) {
    const count = layers[depth]?.length ?? 0;
    const arcRadius = span > 0 ? (count * MIN_ARC) / span : 0;
    const radius = Math.max(previous + RING_STEP, depth * RING_STEP, arcRadius);
    radii.set(depth, radius);
    previous = radius;
  }
  return radii;
}

function ringPosition(angle: number, radius: number): Position {
  return { x: Math.cos(angle) * radius, y: Math.sin(angle) * radius };
}

/**
 * A wedge-based radial tree.
 *
 * Each subtree owns a slice of its parent's wedge proportional to its leaf
 * count, so branches read outward from the root instead of being evenly mixed
 * around each ring. `span` is the full circle for radial and a right-facing fan
 * for the mind map.
 */
function radialTreeLayout(
  graph: ModelGraph,
  span: number,
  startAngle: number,
  preferredRoot?: number | null,
): Map<number, Position> {
  const prepared = prepareComponents(graph, preferredRoot);
  if (prepared.length === 0) return gridLayout(graph.nodes.map((node) => node.id));

  const components: Map<number, Position>[] = [];
  for (const component of prepared) {
    const positions = new Map<number, Position>();
    const radii = ringRadii(component.layers, span);
    positions.set(component.root, { x: 0, y: 0 });

    const placeSubtree = (id: number, angle: number, wedge: number, depth: number): void => {
      const radius = radii.get(depth) ?? depth * RING_STEP;
      positions.set(id, ringPosition(angle, radius));

      const kids = component.children.get(id) ?? [];
      if (kids.length === 0) return;
      const totalLeaves = kids.reduce((sum, child) => sum + (component.leafCount.get(child) ?? 1), 0);
      let cursor = angle - wedge / 2;
      for (const child of kids) {
        const childWedge = wedge * ((component.leafCount.get(child) ?? 1) / totalLeaves);
        const childAngle = kids.length === 1 ? angle : cursor + childWedge / 2;
        placeSubtree(child, childAngle, childWedge, depth + 1);
        cursor += childWedge;
      }
    };

    const rootKids = component.children.get(component.root) ?? [];
    if (rootKids.length > 0) {
      const totalLeaves = rootKids.reduce((sum, child) => sum + (component.leafCount.get(child) ?? 1), 0);
      let cursor = startAngle - span / 2;
      for (const child of rootKids) {
        const childWedge = span * ((component.leafCount.get(child) ?? 1) / totalLeaves);
        const childAngle = rootKids.length === 1 ? startAngle : cursor + childWedge / 2;
        placeSubtree(child, childAngle, childWedge, 1);
        cursor += childWedge;
      }
    }
    components.push(positions);
  }
  return packComponents(components);
}

/** Concentric rings: one ring per BFS depth, evenly spaced and rotated per ring. */
function concentricLayout(graph: ModelGraph, preferredRoot?: number | null): Map<number, Position> {
  const prepared = prepareComponents(graph, preferredRoot);
  if (prepared.length === 0) return gridLayout(graph.nodes.map((node) => node.id));

  const components: Map<number, Position>[] = [];
  for (const component of prepared) {
    const positions = new Map<number, Position>();
    const radii = ringRadii(component.layers, Math.PI * 2);
    positions.set(component.root, { x: 0, y: 0 });
    for (let depth = 1; depth < component.layers.length; depth += 1) {
      const layer = component.layers[depth] ?? [];
      const radius = radii.get(depth) ?? depth * RING_STEP;
      const step = (Math.PI * 2) / Math.max(layer.length, 1);
      const offset = -Math.PI / 2 + (depth % 2 === 0 ? step / 2 : 0);
      layer.forEach((id, index) => {
        positions.set(id, ringPosition(offset + index * step, radius));
      });
    }
    components.push(positions);
  }
  return packComponents(components);
}

/**
 * A two-sided mind map.
 *
 * Splitting the root's subtrees into a left and a right half keeps the height
 * of a bushy estate manageable, which the right-facing fan could not: a fan
 * with 36 leaves had to put all of them on one huge arc. Each side is still a
 * tidy tree, so branches stay readable and every edge leaves the side of a card
 * that faces its child.
 */
function mindmapLayout(graph: ModelGraph, preferredRoot?: number | null): Map<number, Position> {
  const prepared = prepareComponents(graph, preferredRoot);
  if (prepared.length === 0) return gridLayout(graph.nodes.map((node) => node.id));

  const components: Map<number, Position>[] = [];
  for (const component of prepared) {
    const positions = new Map<number, Position>();
    positions.set(component.root, { x: 0, y: 0 });
    const rootKids = component.children.get(component.root) ?? [];

    const sides: Array<{ kids: number[]; direction: 1 | -1 }> = [
      { kids: [], direction: 1 },
      { kids: [], direction: -1 },
    ];
    let rightLeaves = 0;
    let leftLeaves = 0;
    for (const child of rootKids) {
      const leaves = component.leafCount.get(child) ?? 1;
      // Greedy balance by leaf count keeps one rich branch from making the
      // whole map twice as tall as it needs to be.
      if (rightLeaves <= leftLeaves) {
        sides[0].kids.push(child);
        rightLeaves += leaves;
      } else {
        sides[1].kids.push(child);
        leftLeaves += leaves;
      }
    }

    for (const side of sides) {
      const totalLeaves = side.kids.reduce(
        (sum, child) => sum + (component.leafCount.get(child) ?? 1),
        0,
      );
      if (totalLeaves === 0) continue;
      let cursor = -(totalLeaves * V_GAP) / 2;
      const place = (id: number, depth: number): number => {
        const kids = component.children.get(id) ?? [];
        let y: number;
        if (kids.length === 0) {
          y = cursor;
          cursor += V_GAP;
        } else {
          const childYs = kids.map((child) => place(child, depth + 1));
          y = (childYs[0] + childYs[childYs.length - 1]) / 2;
        }
        positions.set(id, { x: side.direction * depth * H_GAP, y });
        return y;
      };
      for (const child of side.kids) place(child, 1);
    }

    components.push(positions);
  }
  return packComponents(components);
}

function splitLayeredRows<T>(items: T[]): T[][] {
  if (items.length === 0) return [];
  const rowCount = Math.ceil(items.length / MODEL_LAYER_MAX_PER_ROW);
  if (rowCount <= 1) return [items];
  const base = Math.floor(items.length / rowCount);
  const extra = items.length % rowCount;
  const rows: T[][] = [];
  let index = 0;
  for (let row = 0; row < rowCount; row += 1) {
    const size = base + (row < extra ? 1 : 0);
    rows.push(items.slice(index, index + size));
    index += size;
  }
  return rows;
}

/**
 * Atlas-style layered layout: one horizontal band per architectural layer,
 * stacked top-to-bottom (L1 upstream at the top, L7 at the bottom), with
 * cards flowing left-to-right inside each band. G and O share the right-hand
 * governance/observability rail. Cards wrap into balanced rows at five per
 * row, and barycentric sweeps order each band by its upstream/downstream
 * neighbours so vertical flows line up.
 */
function layeredLayout(graph: ModelGraph): Map<number, Position> {
  const groups = new Map<LayerKey, ModelGraphNode[]>();
  for (const node of graph.nodes) {
    const list = groups.get(node.layer);
    if (list) list.push(node);
    else groups.set(node.layer, [node]);
  }
  const compareNode = (left: ModelGraphNode, right: ModelGraphNode) =>
    left.label.localeCompare(right.label) || left.id - right.id;
  const allLayers = sortLayerKeys(groups.keys());
  const mainLayers = allLayers.filter((layer) => !MODEL_LAYER_SIDE_CODES.has(layer));
  const sideLayers = allLayers.filter((layer) => MODEL_LAYER_SIDE_CODES.has(layer));
  const orders = new Map<LayerKey, ModelGraphNode[]>();
  for (const layer of allLayers) {
    orders.set(layer, [...(groups.get(layer) ?? [])].sort(compareNode));
  }
  const layerOf = new Map<number, LayerKey>();
  for (const node of graph.nodes) layerOf.set(node.id, node.layer);
  const mainIndex = new Map(mainLayers.map((layer, index) => [layer, index]));
  const neighbours = new Map<number, number[]>();
  for (const link of graph.links) {
    if (!layerOf.has(link.from) || !layerOf.has(link.to)) continue;
    const out = neighbours.get(link.from) ?? [];
    out.push(link.to);
    neighbours.set(link.from, out);
    const incoming = neighbours.get(link.to) ?? [];
    incoming.push(link.from);
    neighbours.set(link.to, incoming);
  }

  const maxCols = Math.max(
    1,
    ...mainLayers.map((layer) => {
      const count = (orders.get(layer) ?? []).length;
      if (count === 0) return 0;
      return Math.ceil(count / Math.ceil(count / MODEL_LAYER_MAX_PER_ROW));
    }),
  );
  const mainWidth = maxCols * MODEL_NODE_WIDTH + Math.max(0, maxCols - 1) * MODEL_LAYER_COLUMN_GAP;
  const mainBandWidth = mainWidth + MODEL_LAYER_BAND_PADDING_X * 2;
  const sideBandLeft = mainLayers.length > 0 ? mainBandWidth + MODEL_LAYER_SIDE_GAP : 0;
  const sideNodeX = sideBandLeft + MODEL_LAYER_BAND_PADDING_X;
  const sideNodes = sideLayers.flatMap((layer) => orders.get(layer) ?? []);

  const place = (): Map<number, Position> => {
    const positions = new Map<number, Position>();
    let y = 0;
    mainLayers.forEach((layer, layerIndex) => {
      const rows = splitLayeredRows(orders.get(layer) ?? []);
      const bandHeight = rows.length === 0
        ? 0
        : MODEL_LAYER_BAND_TOP + rows.length * MODEL_NODE_HEIGHT +
          Math.max(0, rows.length - 1) * MODEL_LAYER_ROW_GAP + MODEL_LAYER_BAND_BOTTOM;
      rows.forEach((row, rowIndex) => {
        const rowY = y + MODEL_LAYER_BAND_TOP +
          rowIndex * (MODEL_NODE_HEIGHT + MODEL_LAYER_ROW_GAP);
        row.forEach((node, column) => {
          positions.set(node.id, {
            x: MODEL_LAYER_BAND_PADDING_X + column * (MODEL_NODE_WIDTH + MODEL_LAYER_COLUMN_GAP),
            y: rowY,
          });
        });
      });
      y += bandHeight;
      if (layerIndex < mainLayers.length - 1) y += MODEL_LAYER_BAND_GAP;
    });

    if (sideNodes.length > 0) {
      const desiredY = (node: ModelGraphNode) => {
        const values = (neighbours.get(node.id) ?? [])
          .filter((id) => mainIndex.has(layerOf.get(id) ?? ''))
          .map((id) => positions.get(id))
          .filter((position): position is Position => position != null)
          .map((position) => position.y + MODEL_NODE_HEIGHT / 2 - MODEL_NODE_HEIGHT / 2);
        if (values.length === 0) return Number.POSITIVE_INFINITY;
        return values.reduce((sum, value) => sum + value, 0) / values.length;
      };
      const orderedSide = [...sideNodes].sort((left, right) => {
        const leftY = desiredY(left);
        const rightY = desiredY(right);
        if (leftY !== rightY) return leftY - rightY;
        return compareNode(left, right);
      });
      let cursor = MODEL_LAYER_BAND_TOP;
      orderedSide.forEach((node) => {
        const wanted = desiredY(node);
        const y = Number.isFinite(wanted) ? Math.max(cursor, wanted) : cursor;
        positions.set(node.id, { x: sideNodeX, y });
        cursor = y + MODEL_NODE_HEIGHT + MODEL_LAYER_SIDE_NODE_GAP;
      });
    }
    return positions;
  };

  const reorder = (positions: Map<number, Position>, layer: LayerKey, wantUpstream: boolean) => {
    const index = mainIndex.get(layer);
    if (index == null) return;
    const nodes = orders.get(layer) ?? [];
    if (nodes.length <= 1) return;
    const centres = new Map<number, number>();
    for (const node of nodes) {
      const peers = (neighbours.get(node.id) ?? []).filter((id) => {
        const otherLayer = layerOf.get(id);
        const otherIndex = otherLayer ? mainIndex.get(otherLayer) : undefined;
        if (otherIndex == null) return false;
        return wantUpstream ? otherIndex < index : otherIndex > index;
      });
      const values = peers
        .map((id) => positions.get(id))
        .filter((value): value is Position => value != null)
        .map((value) => value.x + MODEL_NODE_WIDTH / 2);
      if (values.length > 0) centres.set(node.id, values.reduce((sum, value) => sum + value, 0) / values.length);
    }
    const compare = (left: ModelGraphNode, right: ModelGraphNode) => {
      const leftCentre = centres.get(left.id);
      const rightCentre = centres.get(right.id);
      if (leftCentre !== undefined && rightCentre !== undefined && leftCentre !== rightCentre) {
        return leftCentre - rightCentre;
      }
      if (leftCentre !== undefined && rightCentre === undefined) return -1;
      if (leftCentre === undefined && rightCentre !== undefined) return 1;
      return compareNode(left, right);
    };
    // Same-layer relations constrain left-to-right reading order directly:
    // e.g. L1 must read biz -> product_line -> product -> business_service.
    // Kahn's algorithm with the cross-layer barycenter as the ready-queue
    // priority honours those flows and still aligns upstream/downstream rows.
    const nodeIDs = new Set(nodes.map((node) => node.id));
    const outgoing = new Map<number, number[]>();
    const indegree = new Map<number, number>();
    for (const node of nodes) {
      outgoing.set(node.id, []);
      indegree.set(node.id, 0);
    }
    const seenEdges = new Set<string>();
    for (const link of graph.links) {
      if (link.from === link.to || !nodeIDs.has(link.from) || !nodeIDs.has(link.to)) continue;
      const edgeKey = `${link.from}:${link.to}`;
      if (seenEdges.has(edgeKey)) continue;
      seenEdges.add(edgeKey);
      outgoing.get(link.from)!.push(link.to);
      indegree.set(link.to, (indegree.get(link.to) ?? 0) + 1);
    }
    const byID = new Map(nodes.map((node) => [node.id, node]));
    const ready = nodes.filter((node) => (indegree.get(node.id) ?? 0) === 0);
    const ordered: ModelGraphNode[] = [];
    while (ready.length > 0) {
      ready.sort(compare);
      const next = ready.shift()!;
      ordered.push(next);
      for (const targetID of outgoing.get(next.id) ?? []) {
        const remaining = (indegree.get(targetID) ?? 0) - 1;
        indegree.set(targetID, remaining);
        if (remaining === 0) {
          const target = byID.get(targetID);
          if (target) ready.push(target);
        }
      }
    }
    if (ordered.length < nodes.length) {
      const included = new Set(ordered.map((node) => node.id));
      const cyclic = nodes.filter((node) => !included.has(node.id)).sort(compare);
      ordered.push(...cyclic);
    }
    orders.set(layer, ordered);
  };

  let positions = place();
  // Same-layer flows constrain every band, including a single-layer graph
  // that never enters the forward/backward cross-layer sweeps.
  for (const layer of mainLayers) reorder(positions, layer, true);
  positions = place();
  for (let pass = 0; pass < 3; pass += 1) {
    for (let index = 1; index < mainLayers.length; index += 1) {
      reorder(positions, mainLayers[index], true);
      positions = place();
    }
    for (let index = mainLayers.length - 2; index >= 0; index -= 1) {
      reorder(positions, mainLayers[index], false);
      positions = place();
    }
  }
  return positions;
}

/** Swimlane rectangles for the background behind layered-mode cards. */
export function layeredModelGraphLanes(
  graph: ModelGraph,
  positions: Map<number, Position>,
): LayeredLane[] {
  const groups = new Map<LayerKey, ModelGraphNode[]>();
  for (const node of graph.nodes) {
    if (!positions.has(node.id)) continue;
    const list = groups.get(node.layer);
    if (list) list.push(node);
    else groups.set(node.layer, [node]);
  }
  const layers = sortLayerKeys(groups.keys());
  const mainLayers = layers.filter((layer) => !MODEL_LAYER_SIDE_CODES.has(layer));
  const sideLayers = layers.filter((layer) => MODEL_LAYER_SIDE_CODES.has(layer));
  const mainNodes = mainLayers.flatMap((layer) => groups.get(layer) ?? []);
  const sideNodes = sideLayers.flatMap((layer) => groups.get(layer) ?? []);
  const lanes: LayeredLane[] = [];
  let mainTop = Number.POSITIVE_INFINITY;
  let mainBottom = Number.NEGATIVE_INFINITY;
  if (mainNodes.length > 0) {
    let minX = Number.POSITIVE_INFINITY;
    let maxX = Number.NEGATIVE_INFINITY;
    for (const node of mainNodes) {
      const position = positions.get(node.id)!;
      minX = Math.min(minX, position.x);
      maxX = Math.max(maxX, position.x + MODEL_NODE_WIDTH);
    }
    for (const layer of mainLayers) {
      const nodes = groups.get(layer) ?? [];
      if (nodes.length === 0) continue;
      let minY = Number.POSITIVE_INFINITY;
      let maxY = Number.NEGATIVE_INFINITY;
      for (const node of nodes) {
        const position = positions.get(node.id)!;
        minY = Math.min(minY, position.y);
        maxY = Math.max(maxY, position.y + MODEL_NODE_HEIGHT);
      }
      const top = minY - MODEL_LAYER_BAND_TOP;
      const bottom = maxY + MODEL_LAYER_BAND_BOTTOM;
      mainTop = Math.min(mainTop, top);
      mainBottom = Math.max(mainBottom, bottom);
      lanes.push({
        key: layer,
        layerKeys: [layer],
        x: minX - MODEL_LAYER_BAND_PADDING_X,
        y: top,
        width: maxX - minX + MODEL_LAYER_BAND_PADDING_X * 2,
        height: bottom - top,
      });
    }
  }
  if (sideNodes.length > 0) {
    let minX = Number.POSITIVE_INFINITY;
    let maxX = Number.NEGATIVE_INFINITY;
    let minY = Number.POSITIVE_INFINITY;
    let maxY = Number.NEGATIVE_INFINITY;
    for (const node of sideNodes) {
      const position = positions.get(node.id)!;
      minX = Math.min(minX, position.x);
      maxX = Math.max(maxX, position.x + MODEL_NODE_WIDTH);
      minY = Math.min(minY, position.y);
      maxY = Math.max(maxY, position.y + MODEL_NODE_HEIGHT);
    }
    const top = Number.isFinite(mainTop) ? mainTop : minY - MODEL_LAYER_BAND_TOP;
    const bottom = Math.max(Number.isFinite(mainBottom) ? mainBottom : maxY + MODEL_LAYER_BAND_BOTTOM,
      maxY + MODEL_LAYER_BAND_BOTTOM);
    lanes.push({
      key: sideLayers.join('/'),
      layerKeys: sideLayers,
      x: minX - MODEL_LAYER_BAND_PADDING_X,
      y: top,
      width: maxX - minX + MODEL_LAYER_BAND_PADDING_X * 2,
      height: bottom - top,
    });
  }
  return lanes;
}

type LayeredRect = { id: number; x: number; y: number; width: number; height: number };

function rectOf(id: number, position: Position): LayeredRect {
  return { id, x: position.x, y: position.y, width: MODEL_NODE_WIDTH, height: MODEL_NODE_HEIGHT };
}

function uniquePoints(points: Position[]): Position[] {
  const out: Position[] = [];
  for (const point of points) {
    const last = out[out.length - 1];
    if (last && Math.abs(last.x - point.x) < 0.01 && Math.abs(last.y - point.y) < 0.01) continue;
    out.push(point);
  }
  return out;
}

function simplifyRoute(points: Position[]): Position[] {
  const clean = uniquePoints(points);
  if (clean.length <= 2) return clean;
  const out: Position[] = [clean[0]];
  for (let index = 1; index < clean.length - 1; index += 1) {
    const prev = out[out.length - 1];
    const current = clean[index];
    const next = clean[index + 1];
    const sameX = Math.abs(prev.x - current.x) < 0.01 && Math.abs(current.x - next.x) < 0.01;
    const sameY = Math.abs(prev.y - current.y) < 0.01 && Math.abs(current.y - next.y) < 0.01;
    if (sameX || sameY) continue;
    out.push(current);
  }
  out.push(clean[clean.length - 1]);
  return out;
}

function routeLabelPoint(points: Position[]): Position {
  let best: { a: Position; b: Position; length: number } | null = null;
  for (let index = 0; index < points.length - 1; index += 1) {
    const a = points[index];
    const b = points[index + 1];
    const length = Math.abs(a.x - b.x) + Math.abs(a.y - b.y);
    if (!best || length > best.length) best = { a, b, length };
  }
  if (!best) return { ...(points[0] ?? { x: 0, y: 0 }) };
  return { x: (best.a.x + best.b.x) / 2, y: (best.a.y + best.b.y) / 2 };
}

type Interval = { start: number; end: number };

function mergeIntervals(values: Interval[]): Interval[] {
  if (values.length === 0) return [];
  const sorted = [...values].sort((left, right) => left.start - right.start || left.end - right.end);
  const out: Interval[] = [{ ...sorted[0] }];
  for (let index = 1; index < sorted.length; index += 1) {
    const current = sorted[index];
    const last = out[out.length - 1];
    if (current.start <= last.end + 0.01) last.end = Math.max(last.end, current.end);
    else out.push({ ...current });
  }
  return out;
}

function gapLaneValues(intervals: Interval[], thickness: number, outerMargin: number): number[] {
  const out: number[] = [];
  const merged = mergeIntervals(intervals);
  if (merged.length === 0) return out;
  const outerLeft = merged[0].start - outerMargin;
  const outerRight = merged[merged.length - 1].end + outerMargin;
  for (let lane = 0; lane < 4; lane += 1) {
    out.push(outerLeft - lane * 9);
    out.push(outerRight + lane * 9);
  }
  for (let index = 0; index < merged.length - 1; index += 1) {
    const left = merged[index].end;
    const right = merged[index + 1].start;
    const usable = right - left;
    if (usable <= 2) continue;
    const inset = Math.min(4, usable * 0.15);
    const laneCount = Math.max(1, Math.min(4, Math.floor((usable - inset * 2) / 9)));
    for (let lane = 0; lane < laneCount; lane += 1) {
      out.push(left + inset + (usable - inset * 2) * (lane + 1) / (laneCount + 1));
    }
  }
  void thickness;
  return out;
}

function nearestIndex(sorted: number[], value: number): number {
  let low = 0;
  let high = sorted.length - 1;
  while (low < high) {
    const mid = (low + high) >> 1;
    if (sorted[mid] < value) low = mid + 1;
    else high = mid;
  }
  const candidate = low;
  if (candidate > 0 && Math.abs(sorted[candidate - 1] - value) < Math.abs(sorted[candidate] - value)) {
    return candidate - 1;
  }
  return candidate;
}

class MinHeap<T> {
  private items: Array<{ value: T; priority: number }> = [];
  get size(): number { return this.items.length; }
  push(value: T, priority: number): void {
    const items = this.items;
    items.push({ value, priority });
    let index = items.length - 1;
    while (index > 0) {
      const parent = (index - 1) >> 1;
      if (items[parent].priority <= items[index].priority) break;
      [items[parent], items[index]] = [items[index], items[parent]];
      index = parent;
    }
  }
  pop(): T | undefined {
    const items = this.items;
    if (items.length === 0) return undefined;
    const top = items[0];
    const last = items.pop()!;
    if (items.length > 0) {
      items[0] = last;
      let index = 0;
      for (;;) {
        const left = index * 2 + 1;
        const right = left + 1;
        let smallest = index;
        if (left < items.length && items[left].priority < items[smallest].priority) smallest = left;
        if (right < items.length && items[right].priority < items[smallest].priority) smallest = right;
        if (smallest === index) break;
        [items[smallest], items[index]] = [items[index], items[smallest]];
        index = smallest;
      }
    }
    return top.value;
  }
}

/**
 * Routes layered-mode edges through free corridors in the band layout. The
 * router uses compressed grid lines in gaps between cards, distributes ports
 * across each card side, and penalises reusing segments so parallel edges do
 * not collapse onto the same line. No segment crosses a node rectangle.
 */
export function layeredModelGraphRoutes(
  graph: ModelGraph,
  positions: Map<number, Position>,
): Map<string, LayeredEdgeRoute> {
  const routes = new Map<string, LayeredEdgeRoute>();
  const rects = new Map<number, LayeredRect>();
  for (const node of graph.nodes) {
    const position = positions.get(node.id);
    if (position) rects.set(node.id, rectOf(node.id, position));
  }
  const links = graph.links.filter((link) =>
    link.from !== link.to && rects.has(link.from) && rects.has(link.to));
  if (links.length === 0) return routes;

  type Side = 'left' | 'right' | 'top' | 'bottom';
  type Draft = {
    link: ModelGraphLink;
    sourceRect: LayeredRect;
    targetRect: LayeredRect;
    sourceSide: Side;
    targetSide: Side;
    sourcePoint: Position;
    targetPoint: Position;
    sourceStub: Position;
    targetStub: Position;
  };
  const drafts: Draft[] = links.map((link) => {
    const sourceRect = rects.get(link.from)!;
    const targetRect = rects.get(link.to)!;
    const sourceCentreX = sourceRect.x + MODEL_NODE_WIDTH / 2;
    const targetCentreX = targetRect.x + MODEL_NODE_WIDTH / 2;
    const sourceCentreY = sourceRect.y + MODEL_NODE_HEIGHT / 2;
    const targetCentreY = targetRect.y + MODEL_NODE_HEIGHT / 2;
    let sourceSide: Side;
    let targetSide: Side;
    if (Math.abs(sourceCentreY - targetCentreY) < MODEL_NODE_HEIGHT + 30) {
      if (targetCentreX >= sourceCentreX) {
        sourceSide = 'right';
        targetSide = 'left';
      } else {
        sourceSide = 'left';
        targetSide = 'right';
      }
    } else if (targetCentreY > sourceCentreY) {
      sourceSide = 'bottom';
      targetSide = 'top';
    } else {
      sourceSide = 'top';
      targetSide = 'bottom';
    }
    return {
      link, sourceRect, targetRect, sourceSide, targetSide,
      sourcePoint: { x: 0, y: 0 }, targetPoint: { x: 0, y: 0 },
      sourceStub: { x: 0, y: 0 }, targetStub: { x: 0, y: 0 },
    };
  });

  type Endpoint = { draft: Draft; nodeID: number; role: 'source' | 'target'; side: Side; other: number };
  const endpoints = new Map<string, Endpoint[]>();
  for (const draft of drafts) {
    const sourceKey = `${draft.link.from}:${draft.sourceSide}`;
    const targetKey = `${draft.link.to}:${draft.targetSide}`;
    const source = endpoints.get(sourceKey) ?? [];
    source.push({ draft, nodeID: draft.link.from, role: 'source', side: draft.sourceSide, other: draft.link.to });
    endpoints.set(sourceKey, source);
    const target = endpoints.get(targetKey) ?? [];
    target.push({ draft, nodeID: draft.link.to, role: 'target', side: draft.targetSide, other: draft.link.from });
    endpoints.set(targetKey, target);
  }
  const STUB = 12;
  const stubFor = (rect: LayeredRect, side: Side, point: Position): Position => {
    switch (side) {
      case 'left': return { x: point.x - STUB, y: point.y };
      case 'right': return { x: point.x + STUB, y: point.y };
      case 'top': return { x: point.x, y: point.y - STUB };
      default: return { x: point.x, y: point.y + STUB };
    }
  };
  for (const list of endpoints.values()) {
    const anchor = (item: Endpoint) => {
      const other = rects.get(item.other)!;
      return item.side === 'left' || item.side === 'right'
        ? other.y + MODEL_NODE_HEIGHT / 2
        : other.x + MODEL_NODE_WIDTH / 2;
    };
    list.sort((left, right) =>
      anchor(left) - anchor(right) ||
      left.role.localeCompare(right.role) ||
      left.draft.link.id.localeCompare(right.draft.link.id));
    list.forEach((item, index) => {
      const rect = rects.get(item.nodeID)!;
      const fraction = (index + 1) / (list.length + 1);
      let point: Position;
      switch (item.side) {
        case 'left':
          point = { x: rect.x, y: rect.y + MODEL_NODE_HEIGHT * fraction };
          break;
        case 'right':
          point = { x: rect.x + MODEL_NODE_WIDTH, y: rect.y + MODEL_NODE_HEIGHT * fraction };
          break;
        case 'top':
          point = { x: rect.x + MODEL_NODE_WIDTH * fraction, y: rect.y };
          break;
        default:
          point = { x: rect.x + MODEL_NODE_WIDTH * fraction, y: rect.y + MODEL_NODE_HEIGHT };
      }
      const stub = stubFor(rect, item.side, point);
      if (item.role === 'source') {
        item.draft.sourcePoint = point;
        item.draft.sourceStub = stub;
      } else {
        item.draft.targetPoint = point;
        item.draft.targetStub = stub;
      }
    });
  }

  const MARGIN = 8;
  const inflated = [...rects.values()].map((rect) => ({
    x: rect.x - MARGIN,
    y: rect.y - MARGIN,
    width: rect.width + MARGIN * 2,
    height: rect.height + MARGIN * 2,
  }));
  const xIntervals = inflated.map((rect) => ({ start: rect.x, end: rect.x + rect.width }));
  const yIntervals = inflated.map((rect) => ({ start: rect.y, end: rect.y + rect.height }));
  const xsSet = new Set<number>();
  const ysSet = new Set<number>();
  for (const value of gapLaneValues(xIntervals, 0, 28)) xsSet.add(Math.round(value * 100) / 100);
  for (const value of gapLaneValues(yIntervals, 0, 28)) ysSet.add(Math.round(value * 100) / 100);
  const addCoord = (set: Set<number>, value: number) => set.add(Math.round(value * 100) / 100);
  for (const draft of drafts) {
    addCoord(xsSet, draft.sourcePoint.x); addCoord(xsSet, draft.sourceStub.x);
    addCoord(xsSet, draft.targetPoint.x); addCoord(xsSet, draft.targetStub.x);
    addCoord(ysSet, draft.sourcePoint.y); addCoord(ysSet, draft.sourceStub.y);
    addCoord(ysSet, draft.targetPoint.y); addCoord(ysSet, draft.targetStub.y);
  }
  const xs = [...xsSet].sort((left, right) => left - right);
  const ys = [...ysSet].sort((left, right) => left - right);
  const nx = xs.length;
  const ny = ys.length;
  const blockedPoint = new Uint8Array(nx * ny);
  const insideInflated = (x: number, y: number): boolean => {
    for (const rect of inflated) {
      if (x > rect.x + 0.01 && x < rect.x + rect.width - 0.01 &&
          y > rect.y + 0.01 && y < rect.y + rect.height - 0.01) return true;
    }
    return false;
  };
  for (let iy = 0; iy < ny; iy += 1) {
    for (let ix = 0; ix < nx; ix += 1) {
      if (insideInflated(xs[ix], ys[iy])) blockedPoint[iy * nx + ix] = 1;
    }
  }
  const hBlocked = new Uint8Array(ny * Math.max(0, nx - 1));
  const vBlocked = new Uint8Array(Math.max(0, ny - 1) * nx);
  for (let iy = 0; iy < ny; iy += 1) {
    for (let ix = 0; ix < nx - 1; ix += 1) {
      const fromX = xs[ix];
      const toX = xs[ix + 1];
      const y = ys[iy];
      let blocked = false;
      for (const rect of inflated) {
        if (y > rect.y + 0.01 && y < rect.y + rect.height - 0.01 &&
            fromX < rect.x + rect.width - 0.01 && toX > rect.x + 0.01) {
          blocked = true;
          break;
        }
      }
      if (blocked) hBlocked[iy * (nx - 1) + ix] = 1;
    }
  }
  for (let iy = 0; iy < ny - 1; iy += 1) {
    for (let ix = 0; ix < nx; ix += 1) {
      const x = xs[ix];
      const fromY = ys[iy];
      const toY = ys[iy + 1];
      let blocked = false;
      for (const rect of inflated) {
        if (x > rect.x + 0.01 && x < rect.x + rect.width - 0.01 &&
            fromY < rect.y + rect.height - 0.01 && toY > rect.y + 0.01) {
          blocked = true;
          break;
        }
      }
      if (blocked) vBlocked[iy * nx + ix] = 1;
    }
  }

  const occupancy = new Map<string, number>();
  const segmentKey = (ax: number, ay: number, bx: number, by: number) => {
    if (Math.abs(ay - by) < 0.01) {
      const low = Math.min(ax, bx);
      const high = Math.max(ax, bx);
      return `H:${Math.round(ay)}:${Math.round(low)}:${Math.round(high)}`;
    }
    const low = Math.min(ay, by);
    const high = Math.max(ay, by);
    return `V:${Math.round(ax)}:${Math.round(low)}:${Math.round(high)}`;
  };

  for (const draft of drafts) {
    const startX = nearestIndex(xs, draft.sourceStub.x);
    const startY = nearestIndex(ys, draft.sourceStub.y);
    const endX = nearestIndex(xs, draft.targetStub.x);
    const endY = nearestIndex(ys, draft.targetStub.y);
    const targetKey = `${endX}:${endY}`;
    const startKey = `${startX}:${startY}:2`;
    const gScore = new Map<string, number>();
    const cameFrom = new Map<string, string>();
    const dirOf = new Map<string, number>();
    const heap = new MinHeap<string>();
    gScore.set(startKey, 0);
    dirOf.set(startKey, 2);
    const heuristic = (ix: number, iy: number) =>
      Math.abs(xs[ix] - draft.targetStub.x) + Math.abs(ys[iy] - draft.targetStub.y);
    heap.push(startKey, heuristic(startX, startY));
    let found: string | null = null;
    while (heap.size > 0) {
      const state = heap.pop()!;
      if (state.startsWith(`${targetKey}:`)) {
        found = state;
        break;
      }
      const [ixStr, iyStr, dirStr] = state.split(':');
      const ix = Number(ixStr);
      const iy = Number(iyStr);
      const dir = Number(dirStr);
      const currentCost = gScore.get(state) ?? Number.POSITIVE_INFINITY;
      const moves: Array<{ nx: number; ny: number; ndir: number; length: number; blocked: boolean; key: string }> = [];
      if (ix > 0) {
        moves.push({
          nx: ix - 1, ny: iy, ndir: 0, length: xs[ix] - xs[ix - 1],
          blocked: hBlocked[iy * (nx - 1) + (ix - 1)] === 1,
          key: segmentKey(xs[ix], ys[iy], xs[ix - 1], ys[iy]),
        });
      }
      if (ix < nx - 1) {
        moves.push({
          nx: ix + 1, ny: iy, ndir: 0, length: xs[ix + 1] - xs[ix],
          blocked: hBlocked[iy * (nx - 1) + ix] === 1,
          key: segmentKey(xs[ix], ys[iy], xs[ix + 1], ys[iy]),
        });
      }
      if (iy > 0) {
        moves.push({
          nx: ix, ny: iy - 1, ndir: 1, length: ys[iy] - ys[iy - 1],
          blocked: vBlocked[(iy - 1) * nx + ix] === 1,
          key: segmentKey(xs[ix], ys[iy], xs[ix], ys[iy - 1]),
        });
      }
      if (iy < ny - 1) {
        moves.push({
          nx: ix, ny: iy + 1, ndir: 1, length: ys[iy + 1] - ys[iy],
          blocked: vBlocked[iy * nx + ix] === 1,
          key: segmentKey(xs[ix], ys[iy], xs[ix], ys[iy + 1]),
        });
      }
      for (const move of moves) {
        if (move.blocked || blockedPoint[move.ny * nx + move.nx] === 1) continue;
        const nextKey = `${move.nx}:${move.ny}:${move.ndir}`;
        const overlap = occupancy.get(move.key) ?? 0;
        const bend = dir !== 2 && dir !== move.ndir ? 24 : 0;
        const cost = currentCost + move.length + bend + overlap * 120;
        if (cost >= (gScore.get(nextKey) ?? Number.POSITIVE_INFINITY)) continue;
        gScore.set(nextKey, cost);
        cameFrom.set(nextKey, state);
        dirOf.set(nextKey, move.ndir);
        heap.push(nextKey, cost + heuristic(move.nx, move.ny));
      }
    }
    let gridPoints: Position[];
    if (found) {
      const chain: Position[] = [];
      let cursor: string | null = found;
      while (cursor) {
        const [ixStr, iyStr] = cursor.split(':');
        chain.push({ x: xs[Number(ixStr)], y: ys[Number(iyStr)] });
        cursor = cameFrom.get(cursor) ?? null;
      }
      chain.reverse();
      gridPoints = chain;
    } else {
      gridPoints = [draft.sourceStub, draft.targetStub];
    }
    const points = simplifyRoute([
      draft.sourcePoint,
      ...gridPoints,
      draft.targetPoint,
    ]);
    for (let index = 0; index < points.length - 1; index += 1) {
      const a = points[index];
      const b = points[index + 1];
      const key = segmentKey(a.x, a.y, b.x, b.y);
      occupancy.set(key, (occupancy.get(key) ?? 0) + 1);
    }
    routes.set(draft.link.id, {
      points,
      label: routeLabelPoint(points),
      sourceHandle: `source-${draft.sourceSide}`,
      targetHandle: `target-${draft.targetSide}`,
    });
  }
  return routes;
}

/**
 * Returns the clicked node, every node reachable upstream (parents) or
 * downstream (children), and every relation edge between those nodes. Used
 * by the relation view to highlight a node's complete dependency slice.
 */
export function nodeNeighbourhood(
  graph: ModelGraph,
  nodeID: number,
): { nodes: Set<number>; pairs: Set<string> } {
  const outgoing = new Map<number, number[]>();
  const incoming = new Map<number, number[]>();
  for (const link of graph.links) {
    const out = outgoing.get(link.from) ?? [];
    out.push(link.to);
    outgoing.set(link.from, out);
    const incomingLinks = incoming.get(link.to) ?? [];
    incomingLinks.push(link.from);
    incoming.set(link.to, incomingLinks);
  }
  const walk = (adjacency: Map<number, number[]>): Set<number> => {
    const seen = new Set<number>();
    const stack = [...(adjacency.get(nodeID) ?? [])];
    while (stack.length > 0) {
      const next = stack.pop()!;
      if (next === nodeID || seen.has(next)) continue;
      seen.add(next);
      for (const peer of adjacency.get(next) ?? []) {
        if (peer !== nodeID && !seen.has(peer)) stack.push(peer);
      }
    }
    return seen;
  };
  const nodes = new Set<number>([nodeID]);
  for (const id of walk(incoming)) nodes.add(id);
  for (const id of walk(outgoing)) nodes.add(id);
  const pairs = new Set<string>();
  for (const link of graph.links) {
    if (nodes.has(link.from) && nodes.has(link.to)) pairs.add(`${link.from}:${link.to}`);
  }
  return { nodes, pairs };
}

/** Layers present in the graph, in reading order, for the column legend. */
export function layeredModelGraphKeys(graph: ModelGraph): LayerKey[] {
  return sortLayerKeys(graph.nodes.map((node) => node.layer));
}

export function layoutModelGraph(
  graph: ModelGraph,
  mode: LayoutMode,
  preferredRoot?: number | null,
): Map<number, Position> {
  switch (mode) {
    case 'layered':
      return layeredLayout(graph);
    case 'radial':
      return radialTreeLayout(graph, Math.PI * 2, -Math.PI / 2, preferredRoot);
    case 'concentric':
      return concentricLayout(graph, preferredRoot);
    case 'mindmap':
      return mindmapLayout(graph, preferredRoot);
    case 'tree':
    default:
      return treeLayout(graph, preferredRoot);
  }
}

export function pairKey(pair: TypePair): string {
  return `${pair.parent_id}:${pair.child_id}`;
}

export function pairKeys(pairs: TypePair[]): Set<string> {
  return new Set(pairs.map(pairKey));
}

export function definitionModelIDs(pairs: TypePair[]): number[] {
  return [...new Set(pairs.flatMap((pair) => [pair.parent_id, pair.child_id]))];
}

/**
 * The model a definition starts from: the parent that is never a child.
 * A cyclic definition has no such model, so the first pair's parent is used.
 */
export function definitionRoot(pairs: TypePair[]): number | null {
  if (pairs.length === 0) return null;
  const children = new Set(pairs.map((pair) => pair.child_id));
  return pairs.find((pair) => !children.has(pair.parent_id))?.parent_id ?? pairs[0].parent_id;
}

/** Pairs whose two ends are both in the selection; derived from live relations. */
export function pairsFromSelection(relations: ModelRelation[], selected: ReadonlySet<number>): TypePair[] {
  const seen = new Set<string>();
  const pairs: TypePair[] = [];
  for (const relation of relations) {
    const parentID = relation.parent.type.id;
    const childID = relation.child.type.id;
    if (parentID === childID) continue;
    if (!selected.has(parentID) || !selected.has(childID)) continue;
    const key = `${parentID}:${childID}`;
    if (seen.has(key)) continue;
    seen.add(key);
    pairs.push({ parent_id: parentID, child_id: childID });
  }
  return pairs;
}

/** One readable line for a definition; branching is called out, not flattened. */
export function serviceTreeChainTokens(
  pairs: TypePair[],
  label: (id: number) => string,
): string[] {
  if (pairs.length === 0) return [];
  const children = new Set(pairs.map((pair) => pair.child_id));
  const roots = pairs.map((pair) => pair.parent_id).filter((id) => !children.has(id));
  const start = roots[0] ?? pairs[0].parent_id;
  const tokens = [label(start)];
  let current = start;
  for (let guard = 0; guard <= pairs.length; guard += 1) {
    const childrenOfCurrent = pairs.filter((pair) => pair.parent_id === current);
    if (childrenOfCurrent.length === 0) break;
    if (childrenOfCurrent.length > 1) {
      tokens.push(`+${childrenOfCurrent.length}`);
      break;
    }
    current = childrenOfCurrent[0].child_id;
    tokens.push(label(current));
  }
  return tokens;
}
