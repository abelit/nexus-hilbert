import { describe, expect, it } from 'vitest';

import { placeLineageLayered, type TraceLink } from './lineage';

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
    const models = new Map<number, string>([
      [1, 'biz'],
      [2, 'application_service'],
      [3, 'host'],
      [-1, 'dcim_rack'],
    ]);
    const placed = placeLineageLayered(1, rows, (id) => models.get(id));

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
    const models = new Map<number, string>([
      [10, 'application_service'],
      [20, 'database'],
      [21, 'cache'],
    ]);
    const placed = placeLineageLayered(10, rows, (id) => models.get(id));
    const at = (id: number) => placed.nodes.find((node) => node.id === id)!;
    expect(at(20).x).toBe(at(21).x);
    expect(at(20).y).not.toBe(at(21).y);
    expect(at(10).x).toBeLessThan(at(20).x);
    // An unknown model falls into the unclassified column after every atlas layer.
    const mixed = placeLineageLayered(10, rows, (id) => (id === 21 ? 'custom_model' : models.get(id)));
    const custom = mixed.nodes.find((node) => node.id === 21)!;
    expect(custom.layer).toBe('U');
    expect(custom.x).toBeGreaterThan(mixed.nodes.find((node) => node.id === 20)!.x);
  });
});
