import { describe, expect, it } from 'vitest';

import { buildImpactGraph, parseImpactAnalysis } from './impact-graph';

const rawImpact = {
  start_ci_id: 3078,
  start_model: 'database',
  start_name: 'SMS-数据库1(RW)',
  direction: 'downstream',
  depth_used: 2,
  as_of: '2026-12-28T00:00:00Z',
  truncated: false,
  affected: [
    {
      ci_id: 4731,
      model: 'service_instance',
      name: 'SMS应用实例-prod-001',
      criticality: 'high',
      distance: 2,
      weight: 0.8,
      confidence: 0.8,
      paths: [
        {
          nodes: [3078, 1251, 4731],
          edges: [
            {
              relation_id: 3765,
              relation_type: 'CONTAINS',
              category: 'structure',
              direction: 'src_to_dst',
              propagates: false,
              weight: 0,
              evidence_source: 'legacy',
            },
            {
              relation_id: 8102,
              relation_type: 'DEPENDS_ON',
              category: 'dependency',
              direction: 'dst_to_src',
              propagates: true,
              weight: 0.8,
              confidence: 0.8,
              evidence_source: 'inference',
              observed_at: '2026-12-27T11:20:00Z',
            },
          ],
          weight: 0.8,
          confidence: 0.8,
          low_confidence: false,
        },
      ],
      business_service_ci_ids: [4949],
    },
  ],
  nodes: [
    { ci_id: 3078, type_id: 32, model: 'database', name: 'SMS-数据库1(RW)', criticality: 'high', role: 'start', distance: 0 },
    { ci_id: 1251, type_id: 60, model: 'db_cluster', name: 'SMS-MySQL数据库集群', criticality: '', role: 'context', distance: 1 },
    { ci_id: 4731, type_id: 137, model: 'service_instance', name: 'SMS应用实例-prod-001', criticality: 'high', role: 'affected', distance: 2 },
  ],
  business_services: [{ ci_id: 4949, name: '安全管理（SMS）服务' }],
  counts: { affected: 1, paths: 1, truncated_levels: 0, low_confidence: 0, business_services: 1 },
};

describe('parseImpactAnalysis', () => {
  it('parses an impact result object or a JSON string', () => {
    const fromObject = parseImpactAnalysis(rawImpact);
    const fromString = parseImpactAnalysis(JSON.stringify(rawImpact));

    expect(fromObject).not.toBeNull();
    expect(fromString).not.toBeNull();
    expect(fromString?.start_ci_id).toBe(3078);
    expect(fromString?.affected[0].paths[0].nodes).toEqual([3078, 1251, 4731]);
    expect(fromString?.affected[0].paths[0].edges[0].propagates).toBe(false);
    expect(fromString?.nodes).toHaveLength(3);
    expect(fromString?.business_services[0].name).toBe('安全管理（SMS）服务');
  });

  it('rejects malformed payloads', () => {
    expect(parseImpactAnalysis(null)).toBeNull();
    expect(parseImpactAnalysis('not json')).toBeNull();
    expect(parseImpactAnalysis({ items: [] })).toBeNull();
    expect(parseImpactAnalysis({ start_ci_id: 1 })).toBeNull();
  });

  it('synthesizes node summaries for older results without nodes', () => {
    const legacy = { ...rawImpact, nodes: undefined };
    const parsed = parseImpactAnalysis(legacy);

    expect(parsed).not.toBeNull();
    const nodes = new Map(parsed?.nodes.map((node) => [node.ci_id, node]));
    expect(nodes.get(3078)).toMatchObject({ role: 'start', name: 'SMS-数据库1(RW)' });
    expect(nodes.get(1251)).toMatchObject({ role: 'context', distance: 1 });
    expect(nodes.get(4731)).toMatchObject({ role: 'affected', name: 'SMS应用实例-prod-001', distance: 2 });
  });
});

describe('buildImpactGraph', () => {
  it('lays nodes out by propagation distance and keeps the structural climb edge', () => {
    const result = parseImpactAnalysis(rawImpact)!;
    const graph = buildImpactGraph(result);
    const byID = new Map(graph.nodes.map((node) => [node.ci_id, node]));

    expect(byID.get(3078)?.column).toBe(0);
    expect(byID.get(1251)?.column).toBe(1);
    expect(byID.get(4731)?.column).toBe(2);
    expect(graph.columns).toEqual([
      { distance: 0, count: 1 },
      { distance: 1, count: 1 },
      { distance: 2, count: 1 },
    ]);
    expect(graph.edges).toHaveLength(2);
    expect(graph.edges[0]).toMatchObject({
      source: 3078,
      target: 1251,
      relationType: 'CONTAINS',
      propagates: false,
      evidenceSource: 'legacy',
    });
    expect(graph.edges[1]).toMatchObject({
      source: 1251,
      target: 4731,
      relationType: 'DEPENDS_ON',
      propagates: true,
      confidence: 0.8,
      evidenceSource: 'inference',
    });
  });

  it('deduplicates a traversal edge shared by multiple paths', () => {
    const base = rawImpact.affected[0];
    const result = parseImpactAnalysis({
      ...rawImpact,
      affected: [
        base,
        {
          ...base,
          ci_id: 4732,
          name: 'SMS应用实例-prod-002',
          paths: [
            {
              ...base.paths[0],
              nodes: [3078, 1251, 4732],
            },
          ],
        },
      ],
    })!;
    const graph = buildImpactGraph(result);

    expect(graph.nodes.some((node) => node.ci_id === 4732)).toBe(true);
    const contains = graph.edges.find((edge) => edge.source === 3078 && edge.target === 1251);
    expect(contains?.count).toBe(2);
  });
});
