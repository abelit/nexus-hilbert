import { describe, expect, it } from 'vitest';

import { modelLabel, placeLineageLayered, type TraceLink } from './lineage';

const link = (key: string, source: number, target: number, predicate = 'CALLS'): TraceLink => ({
  key,
  status: 'established',
  source,
  target,
  predicate,
});

describe('layered lineage placement', () => {
  it('puts endpoints in architectural layer columns in atlas order', () => {
    const rows = [
      link('a', 1, 2),
      link('b', 2, 3, 'RUNS_ON'),
      link('c', 3, -1, 'HAS_LOCATION'),
    ];
    const layers = new Map<number, string>([
      [1, 'L1'],
      [2, 'L2'],
      [3, 'L6'],
      [-1, 'L7'],
    ]);
    const placed = placeLineageLayered(1, rows, (id) => layers.get(id));

    expect(placed.layers).toEqual([
      { layer: 'L1', count: 1 },
      { layer: 'L2', count: 1 },
      { layer: 'L6', count: 1 },
      { layer: 'L7', count: 1 },
    ]);
    const at = (id: number) => placed.nodes.find((node) => node.id === id)!;
    expect(at(1).x).toBeLessThan(at(2).x);
    expect(at(2).x).toBeLessThan(at(3).x);
    expect(at(3).x).toBeLessThan(at(-1).x);
    expect([at(1).layer, at(2).layer, at(3).layer, at(-1).layer]).toEqual(['L1', 'L2', 'L6', 'L7']);
  });

  it('shares one column for peers, puts the root first and keeps rows apart', () => {
    const rows = [link('a', 10, 20, 'USES'), link('b', 10, 21, 'USES')];
    const layers = new Map<number, string>([
      [10, 'L2'],
      [20, 'L5'],
      [21, 'L5'],
    ]);
    const placed = placeLineageLayered(10, rows, (id) => layers.get(id));
    const at = (id: number) => placed.nodes.find((node) => node.id === id)!;
    expect(at(20).x).toBe(at(21).x);
    expect(at(20).y).not.toBe(at(21).y);
    expect(at(10).x).toBeLessThan(at(20).x);
    // An unknown model falls into the unclassified column after every atlas layer.
    const mixed = placeLineageLayered(10, rows, (id) => (id === 21 ? '' : layers.get(id)));
    const custom = mixed.nodes.find((node) => node.id === 21)!;
    expect(custom.layer).toBe('U');
    expect(custom.x).toBeGreaterThan(mixed.nodes.find((node) => node.id === 20)!.x);
  });
});

describe('cache model labels', () => {
  it('uses the cache service, cluster and instance names', () => {
    const tr = (zh: string, _en: string) => zh;
    expect(modelLabel('cache', tr)).toBe('缓存服务');
    expect(modelLabel('cache_mw_cluster', tr)).toBe('缓存集群');
    expect(modelLabel('cache_mw_instance', tr)).toBe('缓存实例');
  });
});
