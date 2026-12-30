import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import DashboardPage from './Dashboard';
import { server } from '@/test/msw-server';

describe('DashboardPage', () => {
  beforeEach(() => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    server.use(
      http.get('/api/v1/devices', () =>
        HttpResponse.json({
          items: [
            {
              id: 31,
              name: 'nexus-hilbert-k8s-control-plane',
              hostname: 'nexus-hilbert-k8s-control-plane',
              online: true,
              last_seen_at: '2026-06-29T10:00:00Z',
            },
          ],
          total: 1,
        }),
      ),
      http.get('/api/v1/edges', () =>
        HttpResponse.json({
          items: [
            {
              id: 23,
              name: 'k8s:kind-local:controller',
              status: 'online',
              roles: [],
              access_key_id: 'ak-controller',
              last_seen_at: '2026-06-29T10:00:00Z',
              host_info: null,
              device_id: null,
              agent_version: null,
            },
            {
              id: 24,
              name: 'k8s:kind-local:nexus-hilbert-k8s-control-plane',
              status: 'online',
              roles: [],
              access_key_id: 'ak-node',
              last_seen_at: '2026-06-29T10:00:00Z',
              host_info: { hostname: 'nexus-hilbert-k8s-control-plane', ip_address: '10.0.0.5' },
              device_id: 31,
              agent_version: 'v0.9.0',
            },
            {
              id: 25,
              name: 'created-but-not-installed',
              status: 'offline',
              roles: [],
              access_key_id: 'ak-pending',
              last_seen_at: null,
              host_info: null,
              device_id: null,
              agent_version: null,
            },
          ],
          total: 3,
        }),
      ),
      http.get('/api/v1/k8s/edge-attachments', () =>
        HttpResponse.json({
          items: [
            { edge_id: 23, cluster_id: 1, cluster_name: 'kind-local', cluster_mode: 'full-node', node_name: 'nexus-hilbert-k8s-control-plane', kind: 'k8s-controller' },
            { edge_id: 24, cluster_id: 1, cluster_name: 'kind-local', cluster_mode: 'full-node', node_name: 'nexus-hilbert-k8s-control-plane', kind: 'k8s-node' },
            { edge_id: 24, cluster_id: 1, cluster_name: 'kind-local', cluster_mode: 'full-node', node_name: 'nexus-hilbert-k8s-control-plane', kind: 'k8s-controller-runtime' },
          ],
          total: 3,
        }),
      ),
      http.get('/api/v1/metrics/query_range', () =>
        HttpResponse.json({
          resolution: '1h',
          from: '2026-06-28T10:00:00Z',
          to: '2026-06-29T10:00:00Z',
          matrix: [],
        }),
      ),
      http.get('/api/v1/chat/sessions', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/alerts/incidents', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/usage/today', () => HttpResponse.json({ total_tokens: 0 })),
    );
  });

  it('只统计已注册 Device，不计入 Controller 和未安装的 Edge', async () => {
    render(
      <MemoryRouter>
        <DashboardPage />
      </MemoryRouter>,
    );

    const card = (await screen.findByText('在线设备')).closest('.rounded-xl') as HTMLElement;
    expect(card).not.toBeNull();

    await waitFor(() => {
      expect(within(card).getByText('1')).toBeInTheDocument();
      expect(within(card).getByText('/ 1')).toBeInTheDocument();
    });
    expect(screen.getByText('1 台 →')).toBeInTheDocument();
  });
});


describe('DashboardPage five-level severity', () => {
  beforeEach(() => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    server.use(
      http.get('/api/v1/devices', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/edges', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/k8s/edge-attachments', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/metrics/query_range', () => HttpResponse.json({ resolution: '1h', from: '2026-06-28T10:00:00Z', to: '2026-06-29T10:00:00Z', matrix: [] })),
      http.get('/api/v1/chat/sessions', () => HttpResponse.json({ items: [], total: 0 })),
      http.get('/api/v1/usage/today', () => HttpResponse.json({ total_tokens: 0 })),
      http.get('/api/v1/alerts/incidents', () => HttpResponse.json({ items: [], total: 0 })),
    );
  });

function LocationDisplay() {
  const loc = useLocation();
  return <div data-testid="location">{loc.pathname + loc.search}</div>;
}

const dashIncident = (id: number, severity: string, ruleKey = `rule_${id}`) => ({
  id,
  rule_key: ruleKey,
  rule_name: `Rule ${id}`,
  severity,
  status: 'open',
  summary: `summary ${id}`,
  event_count: 1,
  fired_at: new Date().toISOString(),
  last_fired_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
});

it('renders five severity rows and navigates to the real alerts page', async () => {
  server.use(
    http.get('/api/v1/alerts/incidents', () =>
      HttpResponse.json({
        items: [
          dashIncident(1, 'info'),
          dashIncident(2, 'warning'),
          dashIncident(3, 'important'),
          dashIncident(4, 'critical'),
          dashIncident(5, 'disaster'),
        ],
        total: 5,
      }),
    ),
  );
  render(
    <MemoryRouter>
      <DashboardPage />
      <LocationDisplay />
    </MemoryRouter>,
  );
  const card = (await screen.findByText('告警分级')).closest('section') as HTMLElement;
  for (const label of ['灾难', '严重', '重要', '一般', '信息']) {
    expect(within(card).getByRole('button', { name: new RegExp(label) })).toBeInTheDocument();
  }
  await userEvent.click(within(card).getByRole('button', { name: /灾难/ }));
  expect(screen.getByTestId('location')).toHaveTextContent('/alerts?severity=disaster');
});

it('keeps unknown severities out of info and shows them as unknown', async () => {
  server.use(
    http.get('/api/v1/alerts/incidents', () =>
      HttpResponse.json({ items: [dashIncident(1, 'mystery')], total: 1 }),
    ),
  );
  render(<MemoryRouter><DashboardPage /></MemoryRouter>);
  const card = (await screen.findByText('告警分级')).closest('section') as HTMLElement;
  expect(within(card).getByRole('button', { name: /未知/ })).toBeInTheDocument();
  expect(within(card).getByRole('button', { name: /未知/ })).toBeDisabled();
});
});
