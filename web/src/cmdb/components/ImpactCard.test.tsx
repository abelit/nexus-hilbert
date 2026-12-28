import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { parseImpactAnalysis, type ImpactResult } from '../lib/impact-graph';
import { ImpactCard } from './ImpactCard';

vi.mock('./InstanceDetailPeek', () => ({
  InstanceDetailPeek: ({
    instanceID,
    typeID,
  }: {
    instanceID: number;
    typeID?: number;
  }) => <div data-testid="ci-peek" data-id={String(instanceID)} data-type={String(typeID ?? '')} />,
}));

const flow = vi.hoisted(() => ({
  nodes: [] as Array<{
    id: string;
    type?: string;
    data?: unknown;
    style?: { pointerEvents?: string };
  }>,
  edges: [] as Array<{
    id?: string;
    label?: unknown;
    style?: { strokeDasharray?: string; stroke?: string };
    data?: { impact?: { propagates: boolean; lowConfidence: boolean } };
  }>,
  fitView: vi.fn(),
}));

vi.mock('@xyflow/react', async () => {
  const React = await import('react');
  return {
    ReactFlow: ({
      nodes,
      edges,
      nodeTypes,
      onInit,
    }: {
      nodes: typeof flow.nodes;
      edges: typeof flow.edges;
      nodeTypes?: Record<string, React.ComponentType<{ data: unknown }>>;
      onInit?: (instance: { fitView: typeof flow.fitView }) => void;
    }) => {
      flow.nodes = nodes;
      flow.edges = edges ?? [];
      const instance = React.useMemo(() => ({ fitView: flow.fitView }), []);
      React.useEffect(() => {
        onInit?.(instance);
      }, [instance, onInit]);
      return (
        <div data-testid="impact-graph-flow">
          {nodes.map((node) => {
            const Component = nodeTypes?.[node.type ?? ''];
            if (!Component) return null;
            return <Component key={node.id} data={node.data} />;
          })}
        </div>
      );
    },
    Background: () => null,
    Controls: () => null,
    Handle: () => null,
    MarkerType: { ArrowClosed: 'arrowclosed' },
    Position: { Left: 'left', Right: 'right' },
  };
});

function impactFixture(overrides: Partial<ImpactResult> & { raw?: Record<string, unknown> } = {}): ImpactResult {
  const raw = overrides.raw ?? {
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
  return { ...parseImpactAnalysis(raw)!, ...overrides };
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  flow.nodes = [];
  flow.edges = [];
  flow.fitView.mockClear();
});

describe('ImpactCard', () => {
  it('renders the start, layered chain, business rollup and affected list', () => {
    render(<ImpactCard impact={impactFixture()} />);

    expect(screen.getByTestId('impact-card')).toHaveTextContent('影响面分析');
    expect(screen.getAllByText(/SMS-数据库1\(RW\)/).length).toBeGreaterThan(0);
    expect(screen.getByText(/受影响 1/)).toBeInTheDocument();
    expect(screen.getByText(/深度 2/)).toBeInTheDocument();
    expect(screen.getAllByText(/安全管理（SMS）服务/).length).toBeGreaterThan(0);
    expect(flow.nodes.map((node) => node.id)).toEqual(['3078', '1251', '4731']);
    expect(flow.nodes.every((node) => node.style?.pointerEvents === 'all')).toBe(true);
    expect(flow.edges).toHaveLength(2);
    expect(flow.edges[0].label).toContain('结构');
    expect(flow.edges[0].style?.strokeDasharray).toBe('5 4');
    expect(flow.edges[1].data?.impact).toMatchObject({ propagates: true, lowConfidence: false });
    expect(screen.getAllByText(/SMS应用实例-prod-001/).length).toBeGreaterThan(0);
  });

  it('opens the read-only CI peek from a graph node with its type id', async () => {
    render(<ImpactCard impact={impactFixture()} />);

    await userEvent.click(screen.getByRole('button', { name: '查看 SMS-MySQL数据库集群 详情' }));
    expect(screen.getByTestId('ci-peek')).toHaveAttribute('data-id', '1251');
    expect(screen.getByTestId('ci-peek')).toHaveAttribute('data-type', '60');
  });

  it('expands an affected row into its path and evidence details', async () => {
    render(<ImpactCard impact={impactFixture()} />);

    await userEvent.click(screen.getByRole('button', { name: '展开 SMS应用实例-prod-001 的证据' }));
    const evidence = screen.getByTestId('impact-evidence-4731');
    expect(within(evidence).getByText(/SMS-数据库1\(RW\) → SMS-MySQL数据库集群 → SMS应用实例-prod-001/)).toBeInTheDocument();
    expect(within(evidence).getByText('包含')).toBeInTheDocument();
    expect(within(evidence).getByText('结构上下文')).toBeInTheDocument();
    expect(within(evidence).getByText(/来源 历史数据/)).toBeInTheDocument();
    expect(within(evidence).getByText(/来源 推断/)).toBeInTheDocument();
    expect(within(evidence).getAllByText(/置信度 0.80/).length).toBeGreaterThan(0);
    expect(within(evidence).getByText(/观测于/)).toBeInTheDocument();
  });

  it('shows warnings for truncation, filtering and low confidence', () => {
    render(
      <ImpactCard
        impact={impactFixture({
          truncated: true,
          truncated_levels: [2],
          filtered: true,
          filtered_count: 3,
          counts: { affected: 1, paths: 1, truncated_levels: 1, low_confidence: 1, business_services: 1 },
        })}
      />,
    );

    expect(screen.getByText('结果已截断')).toBeInTheDocument();
    expect(screen.getByText('截断层：第 2 层')).toBeInTheDocument();
    expect(screen.getByText('部分不可见 3')).toBeInTheDocument();
    expect(screen.getByText('低置信度 1')).toBeInTheDocument();
  });

  it('renders an explicit empty state when no affected objects exist', () => {
    render(
      <ImpactCard
        impact={impactFixture({
          affected: [],
          nodes: [],
          business_services: [],
          counts: { affected: 0, paths: 0, truncated_levels: 0, low_confidence: 0, business_services: 0 },
          truncated: false,
          truncated_levels: [],
          filtered: false,
          filtered_count: 0,
        })}
      />,
    );

    expect(screen.getByText('未发现受影响对象')).toBeInTheDocument();
    expect(screen.queryByTestId('impact-graph-canvas')).not.toBeInTheDocument();
  });

  it('uses a cause-chain title for upstream queries', () => {
    render(<ImpactCard impact={impactFixture({ direction: 'upstream' })} />);
    expect(screen.getByText('原因链分析')).toBeInTheDocument();
  });

  it('maximizes and collapses the chain', async () => {
    render(<ImpactCard impact={impactFixture()} />);

    await userEvent.click(screen.getByRole('button', { name: '放大影响链路' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByTestId('impact-graph-modal-canvas')).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');

    await userEvent.click(screen.getByRole('button', { name: '收起影响链路' }));
    expect(screen.getByText('影响面分析')).toBeInTheDocument();
    expect(screen.queryByTestId('impact-graph-canvas')).not.toBeInTheDocument();
  });
});
