import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it, vi } from 'vitest';

import { server } from '@/test/msw-server';
import { selectOption } from '@/test/select-option';
import { traceLinks, placeLineage } from '../lib/lineage';
import type { Lineage } from '../api/lineage';
import InstanceLineagePage from './InstanceLineage';

vi.mock('../components/LineageGraph', () => ({
  LineageGraph: ({
    fullscreen,
    onExitFullscreen,
  }: {
    fullscreen?: boolean;
    onExitFullscreen?: () => void;
  }) => (
    <div data-testid="lineage-graph" data-fullscreen={fullscreen ? 'true' : 'false'}>
      {fullscreen && (
        <button type="button" autoFocus onClick={onExitFullscreen}>关闭全屏</button>
      )}
    </div>
  ),
}));

const graph: Lineage = {
  root_id: 8, as_of: '2026-01-01T00:00:00Z', filtered: false, truncated: false,
  nodes: [
    { id: 8, model: 'host', type_id: 1, alias: '主机', name: 'app-8' },
    { id: 9, model: 'dcim_rack', type_id: 2, alias: '机柜', name: 'rack-9' },
  ],
  edges: [{ id: 2, source: 9, target: 8, status: 'established', upstream: false, downstream: true, predicate: 'HAS_LOCATION', evidence: 'manual' }],
  gaps: [{ ci_id: 9, rule: 'R051', predicate: 'HAS_LOCATION', incoming: true, model: 'dcim_server_room' }],
};

it('keeps stored arrows and places missing facilities downstream without creating CIs', () => {
  const links = traceLinks(graph, 'downstream');
  expect(links.map((e) => [e.source, e.target])).toEqual([[9, 8], [-1, 9]]);
  expect(traceLinks(graph, 'upstream')).toEqual([]);
  expect(placeLineage(8, links).map((n) => n.depth)).toEqual([0, 1, 2]);
  expect(graph.nodes).toHaveLength(2);
});

it('queries application services, business domains and arbitrary instances through the signed-in API', async () => {
  const user = userEvent.setup();
  const queries: string[] = [];
  server.use(
    http.post('/api/v1/cmdb/ci/s', async ({ request }) => {
      const { q } = await request.json() as { q: string };
      queries.push(q);
      const result = [{ ci_id: 8, ci_type: 'host', name: 'Search match' }];
      return HttpResponse.json({ result, numfound: 1 });
    }),
    http.get('/api/v1/cmdb/instances/8/lineage', () => HttpResponse.json(graph)),
  );
  render(<MemoryRouter><InstanceLineagePage /></MemoryRouter>);
  await waitFor(() => expect(queries).toContain('_type:application_service'));
  await selectOption(screen.getByRole('combobox', { name: '查询维度' }), '业务域');
  await waitFor(() => expect(queries).toContain('_type:biz'));
  await selectOption(screen.getByRole('combobox', { name: '查询维度' }), '实例（全部模型）');
  await waitFor(() => expect(queries).toContain(''));
  await user.type(screen.getByLabelText('搜索实例'), '#8{Enter}');
  expect(await screen.findByText('app-8 · #8')).toBeVisible();
  expect(screen.getByText('R051')).toBeVisible();
  await user.type(screen.getByLabelText('筛选链路'), 'rack-9');
  expect(screen.getByText('R051')).toBeVisible();
  await user.click(screen.getByRole('button', { name: /刷新/ }));
  expect(await screen.findByText('app-8 · #8')).toBeVisible();
  const layered = screen.getByRole('button', { name: '按层级' });
  expect(layered).toHaveAttribute('aria-pressed', 'false');
  await user.click(layered);
  expect(layered).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getByRole('button', { name: '关系方向' })).toHaveAttribute('aria-pressed', 'false');
});

it('shows the lineage graph fullscreen and closes it with Escape', async () => {
  const user = userEvent.setup();
  server.use(
    http.post('/api/v1/cmdb/ci/s', () => HttpResponse.json({ result: [], numfound: 0 })),
    http.get('/api/v1/cmdb/instances/8/lineage', () => HttpResponse.json(graph)),
  );
  render(<MemoryRouter initialEntries={['/cmdb/lineage?id=8']}><InstanceLineagePage /></MemoryRouter>);

  const canvas = await screen.findByTestId('lineage-graph');
  expect(canvas).toHaveAttribute('data-fullscreen', 'false');
  await user.click(screen.getByRole('button', { name: '全屏' }));
  expect(canvas).toHaveAttribute('data-fullscreen', 'true');
  expect(screen.getByRole('button', { name: '关闭全屏' })).toHaveFocus();

  await user.keyboard('{Escape}');
  await waitFor(() => expect(canvas).toHaveAttribute('data-fullscreen', 'false'));
  await waitFor(() => expect(screen.getByRole('button', { name: '全屏' })).toHaveFocus());
});

it('shows a partial-result warning on deep links and never calls hidden relations missing', async () => {
  server.use(
    http.post('/api/v1/cmdb/ci/s', () => HttpResponse.json({ result: [], numfound: 0 })),
    http.get('/api/v1/cmdb/instances/8/lineage', () => HttpResponse.json({ ...graph, filtered: true, gaps: [] })),
  );
  render(<MemoryRouter initialEntries={['/cmdb/lineage?id=8']}><InstanceLineagePage /></MemoryRouter>);
  expect(await screen.findByText(/已暂停缺失判定/)).toBeVisible();
  expect(screen.queryByText('R051')).not.toBeInTheDocument();
});
