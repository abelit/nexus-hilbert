import { describe, expect, it } from 'vitest';

import type { CIType, ModelRelation } from '../api/citype';
import type { TypePair } from '../api/preferences';
import {
  MODEL_NODE_HEIGHT,
  MODEL_NODE_WIDTH,
  buildModelGraph,
  definitionModelIDs,
  definitionRoot,
  layeredModelGraphKeys,
  layeredModelGraphLanes,
  layeredModelGraphRoutes,
  layoutModelGraph,
  nodeNeighbourhood,
  pairsFromSelection,
  serviceTreeChainTokens,
} from './model-relation-graph';

const model = (id: number, name: string, layer = '') =>
  ({ id, name, alias: name, icon: '', unique_key: 'name', layer }) as CIType;

const models = [model(1, 'idc'), model(2, 'rack'), model(3, 'host'), model(4, 'switch')];

const relation = (
  parent: number,
  child: number,
  name = '包含',
  pool: CIType[] = models,
  relationTypeID = 1,
  color = '',
): ModelRelation => {
  const side = (type: CIType) => ({
    ctr_id: relationTypeID,
    type,
    attributes: [],
    relation_type: { id: relationTypeID, name, color },
    constraint: '0',
    parent_attr_ids: [],
    child_attr_ids: [],
  });
  return { id: parent * 10 + child, parent: side(pool[parent - 1]), child: side(pool[child - 1]) };
};

const relations = [relation(1, 2), relation(2, 3), relation(1, 4), relation(1, 2)];

describe('the type graph', () => {
  it('dedupes parallel relations and finds the root', () => {
    const graph = buildModelGraph(models, relations);
    expect(graph.nodes.map((node) => node.id).sort()).toEqual([1, 2, 3, 4]);
    // Duplicate relations between 1 and 2 still draw one edge.
    expect(graph.links).toHaveLength(3);
    expect(graph.rootID).toBe(1);
    expect(graph.childrenOf.get(1)).toEqual(new Set([2, 4]));
    expect(graph.parentsOf.get(3)).toEqual(new Set([2]));
  });

  it('keeps the relation type name, code and colour on each link', () => {
    const graph = buildModelGraph(models, [
      relation(1, 2, '包含', models, 7, '#10b981'),
    ]);
    // The canvas builds the cardinality badge from the code and paints the edge
    // with the relation type colour, so the link keeps both.
    expect(graph.links[0]).toMatchObject({
      label: '包含',
      constraint: '0',
      relationTypeID: 7,
      color: '#10b981',
    });
  });

  it('keeps distinct relation types between the same models as separate links', () => {
    const graph = buildModelGraph(models, [
      relation(1, 2, '包含', models, 7, '#10b981'),
      relation(1, 2, '部署于', models, 8, '#f59e0b'),
      relation(1, 2, '包含', models, 7, '#10b981'),
    ]);
    expect(graph.links).toHaveLength(2);
    expect(graph.links.map((link) => link.color).sort()).toEqual(['#10b981', '#f59e0b']);
    expect(new Set(graph.links.map((link) => link.id)).size).toBe(2);
  });

  it('lays every node out deterministically for every mode', () => {
    const graph = buildModelGraph(models, relations);
    for (const mode of ['tree', 'radial', 'concentric', 'mindmap', 'layered'] as const) {
      const first = layoutModelGraph(graph, mode);
      const second = layoutModelGraph(graph, mode);
      expect(first.size).toBe(graph.nodes.length);
      for (const node of graph.nodes) {
        expect(first.get(node.id)).toBeDefined();
        expect(first.get(node.id)).toEqual(second.get(node.id));
      }
      // Two cards must not occupy the same point, whatever the layout.
      const seen = new Set<string>();
      for (const position of first.values()) {
        const key = `${position.x.toFixed(2)}:${position.y.toFixed(2)}`;
        expect(seen.has(key)).toBe(false);
        seen.add(key);
      }
    }
  });

  it('centres a tree parent over its children', () => {
    const graph = buildModelGraph(models, relations);
    const positions = layoutModelGraph(graph, 'tree');
    const parent = positions.get(1)!;
    const first = positions.get(2)!;
    const last = positions.get(4)!;
    expect(parent.y).toBeCloseTo((first.y + last.y) / 2);
  });

  it('balances a mind map on both sides of its root', () => {
    const graph = buildModelGraph(models, relations);
    const positions = layoutModelGraph(graph, 'mindmap');
    const root = positions.get(1)!;
    expect(positions.get(2)!.x).toBeGreaterThan(root.x);
    expect(positions.get(4)!.x).toBeLessThan(root.x);
  });

  it('puts each concentric layer on one ring', () => {
    const graph = buildModelGraph(models, relations);
    const positions = layoutModelGraph(graph, 'concentric');
    const centre = positions.get(1)!;
    const radius = (id: number) => {
      const point = positions.get(id)!;
      return Math.hypot(point.x - centre.x, point.y - centre.y);
    };
    expect(radius(2)).toBeCloseTo(radius(4));
    expect(radius(3)).toBeGreaterThan(radius(2));
  });


  it('stacks layer bands top-to-bottom with cards flowing left-to-right without overlaps', () => {
    const layeredModels = [
      model(1, 'biz', 'L1'),
      model(2, 'application_service', 'L2'),
      model(3, 'database', 'L5'),
      model(4, 'host', 'L6'),
      model(5, 'custom_model', ''),
      model(6, 'cache', 'L5'),
    ];
    const layeredRelations = [
      relation(1, 2, '包含', layeredModels),
      relation(2, 3, '包含', layeredModels),
      relation(2, 6, '包含', layeredModels),
      relation(2, 4, '包含', layeredModels),
      relation(2, 5, '包含', layeredModels),
    ];
    const graph = buildModelGraph(layeredModels, layeredRelations);
    const positions = layoutModelGraph(graph, 'layered');
    const y = (id: number) => positions.get(id)!.y;
    const x = (id: number) => positions.get(id)!.x;
    expect(y(1)).toBeLessThan(y(2));
    expect(y(2)).toBeLessThan(y(3));
    expect(y(3)).toBeLessThan(y(4));
    expect(y(4)).toBeLessThan(y(5));
    // database and cache share layer L5, so they sit in the same band/row.
    expect(y(3)).toBe(y(6));
    expect(x(3)).not.toBe(x(6));
    expect(layeredModelGraphKeys(graph)).toEqual(['L1', 'L2', 'L5', 'L6', 'U']);

    const ids = layeredModels.map((item) => item.id);
    for (let i = 0; i < ids.length; i += 1) {
      for (let j = i + 1; j < ids.length; j += 1) {
        const a = positions.get(ids[i])!;
        const b = positions.get(ids[j])!;
        const overlaps =
          a.x < b.x + MODEL_NODE_WIDTH && b.x < a.x + MODEL_NODE_WIDTH &&
          a.y < b.y + MODEL_NODE_HEIGHT && b.y < a.y + MODEL_NODE_HEIGHT;
        expect(overlaps, `${ids[i]} overlaps ${ids[j]}`).toBe(false);
      }
    }
  });

  it('orders cards inside one layer along their directed flow left-to-right', () => {
    const layeredModels = [
      model(1, 'z-biz', 'L1'),
      model(2, 'a-product_line', 'L1'),
      model(3, 'm-product', 'L1'),
      model(4, 'b-business_service', 'L1'),
    ];
    const layeredRelations = [
      relation(1, 2, '包含', layeredModels),
      relation(2, 3, '包含', layeredModels),
      relation(3, 4, '包含', layeredModels),
    ];
    const graph = buildModelGraph(layeredModels, layeredRelations);
    const positions = layoutModelGraph(graph, 'layered');
    const x = (id: number) => positions.get(id)!.x;
    expect(x(1)).toBeLessThan(x(2));
    expect(x(2)).toBeLessThan(x(3));
    expect(x(3)).toBeLessThan(x(4));
  });

  it('orders cards within a layer left-to-right by their upstream neighbours', () => {
    const layeredModels = [
      model(1, 'up-1', 'L1'),
      model(2, 'up-2', 'L1'),
      model(3, 'down-a', 'L2'),
      model(4, 'down-b', 'L2'),
    ];
    const layeredRelations = [
      relation(2, 3, '包含', layeredModels),
      relation(1, 4, '包含', layeredModels),
    ];
    const graph = buildModelGraph(layeredModels, layeredRelations);
    const positions = layoutModelGraph(graph, 'layered');
    expect(positions.get(1)!.x).toBeLessThan(positions.get(2)!.x);
    // down-b hangs under up-1 (left), so it is placed left of down-a even
    // though its label sorts after down-a.
    expect(positions.get(4)!.x).toBeLessThan(positions.get(3)!.x);
  });

  it('draws a G/O side rail beside the top-to-bottom layer bands', () => {
    const layeredModels = [
      model(1, 'biz', 'L1'),
      model(2, 'app', 'L2'),
      model(3, 'db', 'L5'),
      model(4, 'team', 'G'),
      model(5, 'slo', 'O'),
    ];
    const layeredRelations = [
      relation(1, 2, '包含', layeredModels),
      relation(2, 3, '包含', layeredModels),
      relation(1, 4, '负责', layeredModels),
      relation(2, 5, '目标', layeredModels),
    ];
    const graph = buildModelGraph(layeredModels, layeredRelations);
    const positions = layoutModelGraph(graph, 'layered');
    const lanes = layeredModelGraphLanes(graph, positions);
    const main = lanes.filter((lane) => lane.layerKeys.length === 1 && !lane.key.includes('/'));
    const side = lanes.find((lane) => lane.layerKeys.join('/') === 'G/O');
    expect(main.map((lane) => lane.key)).toEqual(['L1', 'L2', 'L5']);
    expect(side).toBeDefined();
    const mainRight = Math.max(...main.map((lane) => lane.x + lane.width));
    expect(side!.x).toBeGreaterThan(mainRight);
    expect(side!.y).toBeLessThanOrEqual(Math.min(...main.map((lane) => lane.y)));
    expect(side!.y + side!.height).toBeGreaterThanOrEqual(
      Math.max(...main.map((lane) => lane.y + lane.height)),
    );
  });

  it('routes layered edges through empty gaps without crossing cards', () => {
    const layeredModels = [
      model(1, 'biz', 'L1'),
      model(2, 'app-a', 'L2'),
      model(3, 'app-b', 'L2'),
      model(4, 'database', 'L5'),
      model(5, 'host', 'L6'),
    ];
    const layeredRelations = [
      relation(1, 2, '包含', layeredModels, 7, '#10b981'),
      relation(1, 3, '包含', layeredModels, 8, '#f59e0b'),
      relation(2, 4, '调用', layeredModels, 9, '#ef4444'),
      relation(3, 4, '调用', layeredModels, 9, '#ef4444'),
      relation(1, 4, '依赖', layeredModels, 10, '#3b82f6'),
      relation(2, 3, '关联', layeredModels, 11, '#8b5cf6'),
      relation(1, 2, '部署于', layeredModels, 12, '#ec4899'),
      relation(4, 5, '运行于', layeredModels, 13, '#14b8a6'),
    ];
    const graph = buildModelGraph(layeredModels, layeredRelations);
    const positions = layoutModelGraph(graph, 'layered');
    const routes = layeredModelGraphRoutes(graph, positions);
    expect(routes.size).toBe(graph.links.length);
    const rects = layeredModels.map((item) => {
      const position = positions.get(item.id)!;
      return {
        id: item.id,
        left: position.x,
        right: position.x + MODEL_NODE_WIDTH,
        top: position.y,
        bottom: position.y + MODEL_NODE_HEIGHT,
      };
    });
    const signatures = new Set<string>();
    for (const link of graph.links) {
      const route = routes.get(link.id)!;
      expect(route).toBeDefined();
      expect(route.points.length).toBeGreaterThanOrEqual(2);
      expect(route.sourceHandle).toMatch(/^source-(left|right|top|bottom)$/);
      expect(route.targetHandle).toMatch(/^target-(left|right|top|bottom)$/);
      const signature = route.points.map((point) => `${point.x.toFixed(1)},${point.y.toFixed(1)}`).join('|');
      expect(signatures.has(signature)).toBe(false);
      signatures.add(signature);
      for (let index = 0; index < route.points.length - 1; index += 1) {
        const from = route.points[index];
        const to = route.points[index + 1];
        for (const rect of rects) {
          if (Math.abs(from.y - to.y) < 0.01) {
            const left = Math.min(from.x, to.x);
            const right = Math.max(from.x, to.x);
            const crosses = from.y > rect.top + 0.01 && from.y < rect.bottom - 0.01 &&
              left < rect.right - 0.01 && right > rect.left + 0.01;
            expect(crosses, `${link.id} crosses node ${rect.id}`).toBe(false);
          } else if (Math.abs(from.x - to.x) < 0.01) {
            const top = Math.min(from.y, to.y);
            const bottom = Math.max(from.y, to.y);
            const crosses = from.x > rect.left + 0.01 && from.x < rect.right - 0.01 &&
              top < rect.bottom - 0.01 && bottom > rect.top + 0.01;
            expect(crosses, `${link.id} crosses node ${rect.id}`).toBe(false);
          }
        }
      }
    }
    // Parallel relation types between the same pair must not share a route.
    const parallel = routes.get(graph.links.find((link) => link.relationTypeID === 7)!.id)!;
    const parallelOther = routes.get(graph.links.find((link) => link.relationTypeID === 12)!.id)!;
    expect(parallel.points).not.toEqual(parallelOther.points);
  });

  it('derives pairs only from selected models that are actually related', () => {
    const selection = new Set([1, 2, 3]);
    expect(pairsFromSelection(relations, selection)).toEqual([
      { parent_id: 1, child_id: 2 },
      { parent_id: 2, child_id: 3 },
    ]);
    expect(pairsFromSelection(relations, new Set([1, 3]))).toEqual([]);
    expect(definitionModelIDs([{ parent_id: 1, child_id: 2 }, { parent_id: 2, child_id: 3 }])).toEqual([1, 2, 3]);
  });

  it('finds the definition root and tolerates a cycle', () => {
    expect(definitionRoot([{ parent_id: 1, child_id: 2 }, { parent_id: 2, child_id: 3 }])).toBe(1);
    expect(definitionRoot([{ parent_id: 1, child_id: 2 }, { parent_id: 2, child_id: 1 }])).toBe(1);
    expect(definitionRoot([])).toBeNull();
  });

  it('renders a chain and keeps branching visible', () => {
    const chain: TypePair[] = [
      { parent_id: 1, child_id: 2 },
      { parent_id: 2, child_id: 3 },
    ];
    expect(serviceTreeChainTokens(chain, (id) => `m${id}`)).toEqual(['m1', 'm2', 'm3']);
    expect(
      serviceTreeChainTokens(
        [
          { parent_id: 1, child_id: 2 },
          { parent_id: 1, child_id: 4 },
        ],
        (id) => `m${id}`,
      ),
    ).toEqual(['m1', '+2']);
  });
});

describe('nodeNeighbourhood', () => {
  it('includes all transitive upstream and downstream nodes and their edges', () => {
    const models = [1, 2, 3, 4, 5].map((id) => model(id, `m${id}`));
    const graph = buildModelGraph(models, [
      relation(1, 2, '包含', models),
      relation(2, 3, '包含', models),
      relation(2, 4, '包含', models),
      relation(4, 5, '包含', models),
    ]);
    const around = nodeNeighbourhood(graph, 2);
    expect([...around.nodes].sort((a, b) => a - b)).toEqual([1, 2, 3, 4, 5]);
    expect([...around.pairs].sort()).toEqual(['1:2', '2:3', '2:4', '4:5']);

    const leaf = nodeNeighbourhood(graph, 5);
    expect([...leaf.nodes].sort((a, b) => a - b)).toEqual([1, 2, 4, 5]);
    expect([...leaf.pairs].sort()).toEqual(['1:2', '2:4', '4:5']);
  });
});
