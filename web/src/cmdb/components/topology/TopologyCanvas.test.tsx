import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { TopologyGraph } from '../../api/topology';
import { MAX_VISIBLE_NODES, toViewGraph, type ModelSource } from '../../lib/topology-view-graph';
import { ToastProvider } from '../Toast';

const flow = vi.hoisted(() => ({
  fitView: vi.fn(),
  zoomIn: vi.fn(),
  zoomOut: vi.fn(),
  setCenter: vi.fn(),
}));
const exportPng = vi.hoisted(() => vi.fn());

vi.mock('../model-relations/model-topology-export', () => ({ downloadTopologyPng: exportPng }));

vi.mock('../../lib/topology-view-graph', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../lib/topology-view-graph')>();
  return { ...actual, layoutGraph: vi.fn(actual.layoutGraph) };
});

vi.mock('@xyflow/react', async () => {
  const React = await import('react');
  return {
    ReactFlowProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
    useReactFlow: () => flow,
    applyNodeChanges: (
      changes: Array<{ type: string; id?: string; position?: { x: number; y: number } }>,
      nodes: Array<{ id: string; position: { x: number; y: number } }>,
    ) =>
      nodes.map((node) => {
        const change = changes.find((item) => item.id === node.id && item.position);
        return change?.position ? { ...node, position: change.position } : node;
      }),
    ReactFlow: ({
      nodes,
      edges,
      nodeTypes,
      edgeTypes,
      children,
      onPaneClick,
      onNodesChange,
      onMove,
    }: {
      nodes: Array<{ id: string; type: string; data: unknown; position: { x: number; y: number } }>;
      edges: Array<Record<string, unknown>>;
      nodeTypes?: Record<string, React.ComponentType<Record<string, unknown>>>;
      edgeTypes?: Record<string, React.ComponentType<Record<string, unknown>>>;
      children?: React.ReactNode;
      onPaneClick?(event: unknown): void;
      onNodesChange?(changes: Array<Record<string, unknown>>): void;
      onMove?(event: unknown, viewport: { zoom: number }): void;
    }) => (
      <div data-testid="flow-canvas" onClick={() => onPaneClick?.({})}>
        <button
          type="button"
          data-testid="mock-drag"
          onClick={(event) => {
            event.stopPropagation();
            onNodesChange?.([{ type: 'position', id: '100', position: { x: 77, y: 88 } }]);
          }}
        />
        <button
          type="button"
          data-testid="mock-zoom-out"
          onClick={(event) => {
            event.stopPropagation();
            onMove?.({}, { zoom: 0.4 });
          }}
        />
        {nodes.map((node) => {
          const Component = nodeTypes?.[node.type];
          return (
            <div
              key={node.id}
              data-testid={`flow-node-${node.id}`}
              data-position={`${node.position.x},${node.position.y}`}
              onClick={(event) => event.stopPropagation()}
            >
              {Component
                ? React.createElement(Component, { id: node.id, data: node.data, selected: false })
                : null}
            </div>
          );
        })}
        {edges.map((edge) => {
          const Component = edgeTypes?.[String(edge.type)];
          return (
            <div key={String(edge.id)} data-testid={`flow-edge-${String(edge.id)}`}>
              {Component
                ? React.createElement(Component, {
                    ...edge,
                    sourceX: 0,
                    sourceY: 0,
                    targetX: 100,
                    targetY: 0,
                    sourcePosition: 'right',
                    targetPosition: 'left',
                  })
                : null}
            </div>
          );
        })}
        {children}
      </div>
    ),
    Background: () => null,
    BackgroundVariant: {},
    BaseEdge: () => null,
    EdgeLabelRenderer: ({ children }: { children: React.ReactNode }) => <>{children}</>,
    Handle: () => null,
    MiniMap: () => <div data-testid="minimap" />,
    Position: { Left: 'left', Right: 'right', Top: 'top', Bottom: 'bottom' },
    MarkerType: { ArrowClosed: 'arrowclosed' },
    getBezierPath: () => ['M 0 0', 50, 20],
  };
});

import { layoutGraph } from '../../lib/topology-view-graph';
import { TopologyCanvas } from './TopologyCanvas';

const models: ModelSource = {
  1: { name: 'service', alias: '业务系统', icon: 'app', layer: 'L2' },
  2: { name: 'host', alias: '主机', icon: 'host', layer: 'L4' },
  3: { name: 'database', alias: '数据库', icon: 'db', layer: 'L5' },
};

const raw = (over: Partial<TopologyGraph> = {}): TopologyGraph => ({
  nodes: [
    { id: 100, type_id: 1, name: 'order-api' },
    { id: 200, type_id: 2, name: 'host-order-01', expand: { children: 1 } },
  ],
  links: [{ from: 100, to: 200, relation_type_id: 10 }],
  type2meta: { '1': 'app', '2': 'host' },
  relation_types: { '10': { name: '部署于', color: '#10b981' } },
  root_ids: [100],
  ...over,
});

const initialGraph = () => toViewGraph(raw(), models, null);

function view(over: {
  graph?: ReturnType<typeof initialGraph>;
  selectedID?: number | null;
  onSelect?: (node: unknown) => void;
  expandNode?: (id: number, direction: 'children' | 'parents', known: number[], offset?: number) => Promise<TopologyGraph>;
} = {}) {
  return (
    <ToastProvider>
      <TopologyCanvas
        graph={over.graph ?? initialGraph()}
        models={models}
        selectedID={over.selectedID ?? null}
        onSelect={over.onSelect ?? vi.fn()}
        expandNode={over.expandNode}
      />
    </ToastProvider>
  );
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  window.matchMedia = ((query: string) => ({
    matches: query.includes('min-width: 1024px'),
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })) as unknown as typeof window.matchMedia;
  flow.fitView.mockClear();
  flow.zoomIn.mockClear();
  flow.zoomOut.mockClear();
  flow.setCenter.mockClear();
  exportPng.mockReset();
  vi.mocked(layoutGraph).mockClear();
});

describe('TopologyCanvas', () => {
  it('renders nodes, relation labels and toolbar controls', async () => {
    render(view());

    expect(await screen.findByRole('button', { name: 'order-api · 业务系统' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'host-order-01 · 主机' })).toBeInTheDocument();
    expect(screen.getAllByText('部署于').length).toBeGreaterThan(0);
    expect(screen.getByRole('button', { name: '分层泳道' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '层次树' })).toBeInTheDocument();
    expect(screen.getByRole('searchbox', { name: '搜索节点' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '居中' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '全屏' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '导出图片' })).toBeInTheDocument();
  });

  it('does not recompute the layout when selecting, focusing or searching', async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(view({ onSelect }));
    await screen.findByRole('button', { name: 'order-api · 业务系统' });
    const layoutCalls = vi.mocked(layoutGraph).mock.calls.length;
    expect(layoutCalls).toBeGreaterThan(0);

    await user.click(screen.getByRole('button', { name: 'order-api · 业务系统' }));
    expect(onSelect).toHaveBeenCalledWith({ id: 100, typeID: 1, name: 'order-api' });

    fireEvent.mouseEnter(screen.getByRole('button', { name: 'order-api · 业务系统' }));
    fireEvent.mouseLeave(screen.getByRole('button', { name: 'order-api · 业务系统' }));

    await user.type(screen.getByRole('searchbox', { name: '搜索节点' }), 'host');
    expect(screen.getByTestId('topology-search-status')).toHaveTextContent('匹配 1 个节点');
    await user.keyboard('{Escape}');
    expect(screen.getByRole('searchbox', { name: '搜索节点' })).toHaveValue('');

    expect(vi.mocked(layoutGraph).mock.calls.length).toBe(layoutCalls);
  });

  it('expands a node through the callback and collapses it again', async () => {
    const user = userEvent.setup();
    const expandNode = vi.fn().mockResolvedValue(
      raw({
        nodes: [{ id: 300, type_id: 3, name: 'mysql-order' }],
        links: [{ from: 200, to: 300, relation_type_id: 10 }],
        relation_types: { '10': { name: '部署于', color: '#10b981' } },
        root_ids: [],
      }),
    );
    render(view({ expandNode }));

    const badge = await screen.findByRole('button', { name: '展开 1 个下游节点' });
    await user.click(badge);

    expect(expandNode).toHaveBeenCalledWith(200, 'children', expect.arrayContaining([100, 200]));
    expect(await screen.findByRole('button', { name: 'mysql-order · 数据库' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '收起下游节点' }));
    expect(screen.queryByRole('button', { name: 'mysql-order · 数据库' })).not.toBeInTheDocument();
  });

  it('shows a truncation banner and reports expansion errors without losing the graph', async () => {
    const user = userEvent.setup();
    const expandNode = vi.fn().mockResolvedValue(
      raw({
        nodes: [{ id: 300, type_id: 3, name: 'mysql-order' }],
        links: [{ from: 200, to: 300, relation_type_id: 10 }],
        root_ids: [],
        truncated: true,
      }),
    );
    render(view({ expandNode }));

    await user.click(await screen.findByRole('button', { name: '展开 1 个下游节点' }));
    expect(await screen.findByTestId('topology-truncated')).toHaveTextContent(
      '部分邻居未显示（超过单次上限）',
    );
    expect(screen.getByRole('button', { name: 'order-api · 业务系统' })).toBeInTheDocument();
  });

  it('reports an expansion error and keeps the current graph', async () => {
    const user = userEvent.setup();
    const expandNode = vi.fn().mockRejectedValue(new Error('boom'));
    render(view({ expandNode }));

    await user.click(await screen.findByRole('button', { name: '展开 1 个下游节点' }));
    expect(await screen.findByText('boom')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'order-api · 业务系统' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'host-order-01 · 主机' })).toBeInTheDocument();
  });

  it('toggles edge labels, switches layout mode and exports PNG', async () => {
    const user = userEvent.setup();
    render(view());
    await screen.findByRole('button', { name: 'order-api · 业务系统' });

    expect(screen.getAllByTestId('edge-label').length).toBeGreaterThan(0);
    await user.click(screen.getByRole('button', { name: '隐藏标签' }));
    expect(screen.queryAllByTestId('edge-label')).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: '显示标签' }));
    expect(screen.getAllByTestId('edge-label').length).toBeGreaterThan(0);

    const tree = screen.getByRole('button', { name: '层次树' });
    await user.click(tree);
    expect(tree).toHaveAttribute('aria-pressed', 'true');

    await user.click(screen.getByRole('button', { name: '导出图片' }));
    await waitFor(() => expect(exportPng).toHaveBeenCalledTimes(1));
  });

  it('preserves both branches when two expansions finish out of order', async () => {
    const user = userEvent.setup();
    const graph = toViewGraph(
      raw({
        nodes: [
          { id: 100, type_id: 1, name: 'order-api', expand: { children: 1 } },
          { id: 200, type_id: 1, name: 'pay-api', expand: { children: 1 } },
        ],
        links: [],
        root_ids: [100, 200],
      }),
      models,
      null,
    );
    const resolvers: Record<number, (value: TopologyGraph) => void> = {};
    const expandNode = vi.fn(
      (id: number) => new Promise<TopologyGraph>((resolve) => { resolvers[id] = resolve; }),
    );
    render(view({ graph, expandNode }));

    const badges = await screen.findAllByRole('button', { name: '展开 1 个下游节点' });
    expect(badges[0]).toHaveAttribute('aria-expanded', 'false');
    await user.click(badges[0]);
    await user.click(badges[1]);

    resolvers[100](
      raw({
        nodes: [{ id: 300, type_id: 1, name: 'order-child' }],
        links: [{ from: 100, to: 300, relation_type_id: 10 }],
        root_ids: [],
      }),
    );
    resolvers[200](
      raw({
        nodes: [{ id: 400, type_id: 1, name: 'pay-child' }],
        links: [{ from: 200, to: 400, relation_type_id: 10 }],
        root_ids: [],
      }),
    );

    expect(await screen.findByRole('button', { name: 'order-child · 业务系统' })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'pay-child · 业务系统' })).toBeInTheDocument();
  });

  it('fetches the remaining neighbors with an offset after a truncated expansion', async () => {
    const user = userEvent.setup();
    const expandNode = vi.fn()
      .mockResolvedValueOnce(
        raw({
          nodes: [
            { id: 300, type_id: 3, name: 'db-a' },
            { id: 301, type_id: 3, name: 'db-b' },
          ],
          links: [
            { from: 200, to: 300, relation_type_id: 10 },
            { from: 200, to: 301, relation_type_id: 10 },
          ],
          root_ids: [],
          truncated: true,
          total: 3,
        }),
      )
      .mockResolvedValueOnce(
        raw({
          nodes: [{ id: 302, type_id: 3, name: 'db-c' }],
          links: [{ from: 200, to: 302, relation_type_id: 10 }],
          root_ids: [],
          total: 3,
        }),
      );
    const graph = toViewGraph(
      raw({
        nodes: [
          { id: 100, type_id: 1, name: 'order-api' },
          { id: 200, type_id: 2, name: 'host-order-01', expand: { children: 3 } },
        ],
        links: [{ from: 100, to: 200, relation_type_id: 10 }],
        root_ids: [100],
      }),
      models,
      null,
    );
    render(view({ graph, expandNode }));

    await user.click(await screen.findByRole('button', { name: '展开 3 个下游节点' }));
    await screen.findByRole('button', { name: 'db-b · 数据库' });
    await user.click(screen.getByRole('button', { name: '收起下游节点' }));
    expect(screen.queryByRole('button', { name: 'db-b · 数据库' })).not.toBeInTheDocument();

    await user.click(await screen.findByRole('button', { name: '展开 3 个下游节点' }));
    await screen.findByRole('button', { name: 'db-c · 数据库' });
    expect(expandNode).toHaveBeenLastCalledWith(200, 'children', expect.any(Array), 2);
  });

  it('keeps a dragged node position when selection re-renders the page', async () => {
    const user = userEvent.setup();
    const firstSelect = vi.fn();
    const graph = initialGraph();
    const { rerender } = render(view({ graph, onSelect: firstSelect }));
    await screen.findByRole('button', { name: 'order-api · 业务系统' });

    await user.click(screen.getByTestId('mock-drag'));
    expect(screen.getByTestId('flow-node-100')).toHaveAttribute('data-position', '77,88');

    rerender(view({ graph, onSelect: vi.fn() }));
    await user.click(screen.getByRole('button', { name: 'order-api · 业务系统' }));
    expect(screen.getByTestId('flow-node-100')).toHaveAttribute('data-position', '77,88');
  });

  it('shows only the focused path labels and keeps them when zoomed out', async () => {
    const user = userEvent.setup();
    const graph = toViewGraph(
      raw({
        nodes: [
          { id: 100, type_id: 1, name: 'order-api' },
          { id: 200, type_id: 2, name: 'host-order-01' },
          { id: 300, type_id: 3, name: 'mysql-order' },
        ],
        links: [
          { from: 100, to: 200, relation_type_id: 10 },
          { from: 200, to: 300, relation_type_id: 10 },
        ],
        root_ids: [100],
      }),
      models,
      null,
    );
    render(view({ graph }));
    await screen.findByRole('button', { name: 'order-api · 业务系统' });
    expect(screen.getAllByTestId('edge-label').length).toBe(2);

    await user.click(screen.getByRole('button', { name: 'order-api · 业务系统' }));
    await waitFor(() => expect(screen.getAllByTestId('edge-label').length).toBe(1));

    await user.click(screen.getByTestId('mock-zoom-out'));
    expect(screen.getAllByTestId('edge-label').length).toBe(1);

    await user.click(screen.getByRole('button', { name: '重置聚焦' }));
    expect(screen.queryAllByTestId('edge-label')).toHaveLength(0);
  });

  it('renders a 402-node view instead of blocking it', async () => {
    const nodes = Array.from({ length: 402 }, (_, i) => ({ id: i + 1, type_id: 1, name: `svc-${i}` }));
    const links = Array.from({ length: 401 }, (_, i) => ({
      from: 1,
      to: i + 2,
      relation_type_id: 10,
    }));
    const graph = toViewGraph(raw({ nodes, links, root_ids: [1] }), models, null);
    render(view({ graph }));
    expect(await screen.findByTestId('flow-node-402')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('blocks rendering above the visible node cap with a clear message', async () => {
    const nodes = Array.from({ length: MAX_VISIBLE_NODES + 1 }, (_, i) => ({
      id: i + 1,
      type_id: 1,
      name: `node-${i}`,
    }));
    const links = Array.from({ length: MAX_VISIBLE_NODES }, (_, i) => ({
      from: 1,
      to: i + 2,
      relation_type_id: 10,
    }));
    const graph = toViewGraph(raw({ nodes, links, root_ids: [1] }), models, null);
    render(view({ graph }));
    expect(await screen.findByRole('alert')).toHaveTextContent(`超过 ${MAX_VISIBLE_NODES} 个`);
  });
});
