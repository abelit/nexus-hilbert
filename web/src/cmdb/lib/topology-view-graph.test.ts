import { describe, expect, it } from 'vitest';

import type { TopologyGraph } from '../api/topology';
import {
  MAX_VISIBLE_NODES,
  layoutLayeredGraph,
  layoutTreeGraph,
  matchNodes,
  mergeGraphs,
  neighborSet,
  toViewGraph,
  visibleSubgraph,
} from './topology-view-graph';

const models = {
  1: { name: 'service', alias: '业务系统', icon: 'app', layer: 'L2' },
  2: { name: 'host', alias: '主机', icon: 'host', layer: 'L4' },
  3: { name: 'database', alias: '数据库', icon: 'db', layer: 'L5' },
};

const raw = (over: Partial<TopologyGraph> = {}): TopologyGraph => ({
  nodes: [
    { id: 100, type_id: 1, name: 'order-api' },
    { id: 200, type_id: 2, name: 'host-order-01' },
  ],
  links: [{ from: 100, to: 200, relation_type_id: 10 }],
  type2meta: { '1': 'icon-app', '2': 'icon-host' },
  relation_types: { '10': { name: '部署于', color: '#10b981' } },
  root_ids: [100],
  ...over,
});

describe('the view graph model', () => {
  it('maps model metadata, relation types and root ids onto the raw graph', () => {
    const graph = toViewGraph(raw(), models, null);
    const node = graph.nodes.get(100)!;
    expect(node).toMatchObject({
      id: 100,
      modelName: 'service',
      modelAlias: '业务系统',
      icon: 'icon-app',
      layer: 'L2',
    });
    expect(graph.nodes.get(200)!.layer).toBe('L4');
    expect(graph.links).toHaveLength(1);
    expect(graph.links[0]).toMatchObject({
      from: 100,
      to: 200,
      relationTypeID: 10,
      relationName: '部署于',
      relationColor: '#10b981',
      via: null,
    });
    expect(graph.rootIDs).toEqual([100]);
  });

  it('merges expansions without duplicating nodes or parallel edges', () => {
    const initial = toViewGraph(raw(), models, null);
    const expanded = toViewGraph(
      raw({
        nodes: [
          { id: 200, type_id: 2, name: 'host-order-01', expand: { children: 2 } },
          { id: 300, type_id: 3, name: 'mysql-order' },
        ],
        links: [
          { from: 100, to: 200, relation_type_id: 10 },
          { from: 200, to: 300, relation_type_id: 11 },
        ],
        relation_types: { '11': { name: '依赖', color: '#ef4444' } },
        root_ids: [],
      }),
      models,
      '200:children',
    );
    const merged = mergeGraphs(initial, expanded);
    expect([...merged.nodes.keys()].sort()).toEqual([100, 200, 300]);
    expect(merged.links).toHaveLength(2);
    // The initial edge keeps its null via so it stays visible without expansion.
    expect(merged.links.find((link) => link.to === 200)!.via).toBeNull();
    expect(merged.links.find((link) => link.to === 300)!.via).toBe('200:children');
    expect(merged.rootIDs).toEqual([100]);
    expect(merged.nodes.get(200)!.expand).toEqual({ children: 2 });
  });

  it('shows expansion links only while their key is expanded and keeps diamond nodes', () => {
    const initial = toViewGraph(
      raw({
        nodes: [
          { id: 100, type_id: 1, name: 'order-api' },
          { id: 150, type_id: 1, name: 'pay-api' },
        ],
        links: [{ from: 100, to: 150, relation_type_id: 10 }],
        root_ids: [100, 150],
      }),
      models,
      null,
    );
    const fromFirst = toViewGraph(
      raw({
        nodes: [{ id: 300, type_id: 3, name: 'mysql-order' }],
        links: [{ from: 100, to: 300, relation_type_id: 10 }],
        root_ids: [],
      }),
      models,
      '100:children',
    );
    const fromSecond = toViewGraph(
      raw({
        nodes: [{ id: 300, type_id: 3, name: 'mysql-order' }],
        links: [{ from: 150, to: 300, relation_type_id: 10 }],
        root_ids: [],
      }),
      models,
      '150:children',
    );
    const graph = mergeGraphs(mergeGraphs(initial, fromFirst), fromSecond);

    const collapsed = visibleSubgraph(graph, new Set(), graph.rootIDs);
    expect([...collapsed.nodes.keys()].sort()).toEqual([100, 150]);

    const oneExpanded = visibleSubgraph(graph, new Set(['100:children']), graph.rootIDs);
    expect([...oneExpanded.nodes.keys()].sort()).toEqual([100, 150, 300]);
    expect(oneExpanded.links).toHaveLength(2);

    // 300 is reachable through either expanded root; collapsing one keeps it.
    const stillExpanded = visibleSubgraph(graph, new Set(['150:children']), graph.rootIDs);
    expect(stillExpanded.nodes.has(300)).toBe(true);
    expect(stillExpanded.links.filter((link) => link.via).map((link) => link.via)).toEqual(['150:children']);

    const missingBranch = toViewGraph(
      raw({
        nodes: [{ id: 400, type_id: 1, name: 'stock-api' }],
        links: [{ from: 150, to: 400, relation_type_id: 10 }],
        root_ids: [],
      }),
      models,
      '150:children',
    );
    const graphWith400 = mergeGraphs(graph, missingBranch);
    const hiddenAgain = visibleSubgraph(graphWith400, new Set(['100:children']), graph.rootIDs);
    expect(hiddenAgain.nodes.has(400)).toBe(false);
    expect(hiddenAgain.nodes.has(300)).toBe(true);
  });

  it('computes one-hop neighbors and matches search text case-insensitively', () => {
    const graph = toViewGraph(raw(), models, null);
    const neighbors = neighborSet(graph.links, 100);
    expect([...neighbors].sort()).toEqual([100, 200]);
    expect([...matchNodes(graph.nodes, 'ORDER-API')]).toEqual([100]);
    expect([...matchNodes(graph.nodes, '主机')]).toEqual([200]);
    expect([...matchNodes(graph.nodes, 'missing')]).toEqual([]);
  });

  it('lays out layered columns deterministically with roots first and no overlaps', () => {
    const graph = toViewGraph(
      raw({
        nodes: [
          { id: 100, type_id: 1, name: 'order-api' },
          { id: 101, type_id: 1, name: 'pay-api' },
          { id: 200, type_id: 2, name: 'host-a' },
          { id: 300, type_id: 3, name: 'mysql' },
        ],
        links: [
          { from: 100, to: 200, relation_type_id: 10 },
          { from: 101, to: 200, relation_type_id: 10 },
          { from: 200, to: 300, relation_type_id: 10 },
        ],
        root_ids: [101],
      }),
      models,
      null,
    );
    const nodes = [...graph.nodes.values()];
    const links = graph.links;
    const first = layoutLayeredGraph(nodes, links, graph.rootIDs);
    const second = layoutLayeredGraph(nodes, links, graph.rootIDs);
    expect(first).toEqual(second);
    expect(first.get(100)!.x).toBe(first.get(101)!.x);
    expect(first.get(200)!.x).toBeGreaterThan(first.get(100)!.x);
    expect(first.get(300)!.x).toBeGreaterThan(first.get(200)!.x);
    // Root sorts before non-root in the same column.
    expect(first.get(101)!.y).toBeLessThan(first.get(100)!.y);
    const points = [...first.values()].map((p) => `${p.x.toFixed(2)}:${p.y.toFixed(2)}`);
    expect(new Set(points).size).toBe(points.length);
    expect(MAX_VISIBLE_NODES).toBeGreaterThanOrEqual(1000);
  });

  it('wraps a large single-layer graph into multiple sub-columns', () => {
    const nodes = Array.from({ length: 60 }, (_, i) => ({
      id: i + 1,
      typeID: 1,
      name: `svc-${String(i).padStart(2, '0')}`,
      modelName: 'service',
      modelAlias: '业务系统',
      icon: '',
      layer: 'L2',
    }));
    const positions = layoutLayeredGraph(nodes, [], [1]);
    const xs = new Set([...positions.values()].map((p) => p.x));
    expect(xs.size).toBeGreaterThan(1);
    const points = [...positions.values()].map((p) => `${p.x.toFixed(2)}:${p.y.toFixed(2)}`);
    expect(new Set(points).size).toBe(points.length);
    // Each sub-column stays a readable height instead of one 60-row tower.
    for (const x of xs) {
      const rows = [...positions.values()].filter((p) => p.x === x).length;
      expect(rows).toBeLessThanOrEqual(24);
    }
    expect(MAX_VISIBLE_NODES).toBeGreaterThanOrEqual(1000);
  });

  it('lays out the tree mode deterministically with unique positions', () => {
    const graph = toViewGraph(raw(), models, null);
    const nodes = [...graph.nodes.values()];
    const first = layoutTreeGraph(nodes, graph.links);
    const second = layoutTreeGraph(nodes, graph.links);
    expect(first).toEqual(second);
    expect(first.size).toBe(2);
    expect(first.get(200)!.x).toBeGreaterThan(first.get(100)!.x);
    expect(new Set([...first.values()].map((p) => `${p.x}:${p.y}`)).size).toBe(2);
  });
});
