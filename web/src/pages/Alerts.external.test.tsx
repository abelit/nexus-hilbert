import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';

import { server } from '@/test/msw-server';
import Alerts from './Alerts';

it('renders the external alert tab from ?source=external', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/federation/center-filters/summaries', () =>
      HttpResponse.json({
        items: [{ key: 'mine', name: '我的告警', usage: 'both', identity_required: true }],
        total: 1,
      }),
    ),
    http.get('/api/v1/federation/columns', () =>
      HttpResponse.json({
        items: [
          { key: 'severity', kind: 'builtin', path: 'alert.labels.severity', render: 'badge', visible: true, position: 0 },
          { key: 'status', kind: 'builtin', path: 'status', render: 'badge', visible: true, position: 1 },
          { key: 'alertname', kind: 'builtin', path: 'alertname', render: 'text', visible: true, position: 2 },
          { key: 'summary', kind: 'builtin', path: 'annotations.summary', render: 'text', visible: true, position: 3 },
          { key: 'host', kind: 'builtin', path: 'alert.labels.host', render: 'text', visible: true, position: 4 },
          { key: 'created', kind: 'builtin', path: 'created_at', render: 'time', visible: true, position: 5 },
        ],
        total: 6,
      }),
    ),
    http.get('/api/v1/federation/alerts/stats', () =>
      HttpResponse.json({
        kind: 'external_alert',
        configured: true,
        total: 1,
        by_status: { firing: 1 },
        by_severity: { critical: 1 },
        window_days: 7,
      }),
    ),
    http.get('/api/v1/federation/alerts', () =>
      HttpResponse.json({
        kind: 'external_alert',
        configured: true,
        total: 1,
        page: 1,
        page_size: 50,
        pages: 1,
        items: [
          {
            _id: 'a1',
            status: 'firing',
            alertname: 'DiskFull',
            alert: { labels: { severity: 'critical', host: 'web-1' } },
            annotations: { summary: 'disk above 90%' },
            created_at: new Date().toISOString(),
          },
        ],
      }),
    ),
  );

  render(
    <MemoryRouter initialEntries={['/alerts?source=external']}>
      <Alerts />
    </MemoryRouter>,
  );

  expect(screen.getByRole('tab', { name: '外部告警' })).toBeInTheDocument();
  await waitFor(() => expect(screen.getByText('DiskFull')).toBeInTheDocument());
  expect(screen.getByText('web-1')).toBeInTheDocument();
  expect(screen.getByText('disk above 90%')).toBeInTheDocument();
  expect(screen.getByText('总数')).toBeInTheDocument();

  await userEvent.click(screen.getByText('DiskFull'));
  expect(screen.getByRole('dialog')).toBeInTheDocument();
  expect(screen.getByText('外部告警详情')).toBeInTheDocument();
});

it('offers five severity options on the external alert filter and keeps raw badge text', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const queries: string[] = [];
  server.use(
    http.get('/api/v1/federation/center-filters/summaries', () => HttpResponse.json({ items: [], total: 0 })),
    http.get('/api/v1/federation/columns', () =>
      HttpResponse.json({
        items: [
          { key: 'severity', kind: 'builtin', path: 'alert.labels.severity', render: 'badge', visible: true, position: 0 },
          { key: 'alertname', kind: 'builtin', path: 'alertname', render: 'text', visible: true, position: 1 },
        ],
        total: 2,
      }),
    ),
    http.get('/api/v1/federation/alerts/stats', () =>
      HttpResponse.json({
        kind: 'external_alert', configured: true, total: 2,
        by_status: { firing: 2 }, by_severity: { important: 1, disaster: 1 }, window_days: 7,
      }),
    ),
    http.get('/api/v1/federation/alerts', ({ request }) => {
      queries.push(new URL(request.url).search);
      return HttpResponse.json({
        kind: 'external_alert', configured: true, total: 2, page: 1, page_size: 50, pages: 1,
        items: [
          { _id: 'a1', status: 'firing', alertname: 'IfErr', alert: { labels: { severity: 'important' } }, created_at: new Date().toISOString() },
          { _id: 'a2', status: 'firing', alertname: 'Down', alert: { labels: { severity: 'disaster' } }, created_at: new Date().toISOString() },
        ],
      });
    }),
  );
  render(
    <MemoryRouter initialEntries={['/alerts?source=external']}>
      <Alerts />
    </MemoryRouter>,
  );
  await waitFor(() => expect(screen.getByText('IfErr')).toBeInTheDocument());
  const importantBadge = screen.getAllByText('important').find((el) => el.getAttribute('data-slot') === 'badge');
  const disasterBadge = screen.getAllByText('disaster').find((el) => el.getAttribute('data-slot') === 'badge');
  expect(importantBadge).toHaveAttribute('data-tone', 'warning');
  expect(disasterBadge).toHaveAttribute('data-tone', 'danger');

  await userEvent.click(screen.getByRole('combobox', { name: '级别' }));
  for (const label of ['全部', '灾难', '严重', '重要', '一般', '信息']) {
    expect(await screen.findByRole('option', { name: label })).toBeInTheDocument();
  }
  expect(screen.queryByRole('option', { name: '控制信号' })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('option', { name: '重要' }));
  await waitFor(() => expect(queries.some((q) => q.includes('severity=important'))).toBe(true));
});
