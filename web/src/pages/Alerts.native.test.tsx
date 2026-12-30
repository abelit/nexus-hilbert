import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';

import { server } from '@/test/msw-server';
import Alerts from './Alerts';

const incident = (id: number, severity: string) => ({
  id,
  rule_key: `rule_${id}`,
  rule_name: `Rule ${id}`,
  severity,
  status: 'open',
  summary: `summary ${id}`,
  target_type: 'device',
  target_id: '7',
  target_name: 'node-a1',
  event_count: 1,
  fired_at: new Date().toISOString(),
  last_fired_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
});

beforeEach(() => localStorage.setItem('nexus-hilbert-locale', 'zh-CN'));

it('filters via five-level options and honors ?severity= deep links', async () => {
  const queries: string[] = [];
  server.use(
    http.get('/api/v1/alerts/incidents', ({ request }) => {
      queries.push(new URL(request.url).search);
      return HttpResponse.json({ items: [incident(1, 'disaster')], total: 1 });
    }),
    http.get('/api/v1/edges', () => HttpResponse.json({ items: [], total: 0 })),
  );

  render(
    <MemoryRouter initialEntries={['/alerts?severity=disaster']}>
      <Alerts />
    </MemoryRouter>,
  );

  await waitFor(() => expect(screen.getByText('Rule 1')).toBeInTheDocument());
  expect(queries.some((q) => q.includes('severity=disaster'))).toBe(true);

  const severityGroup = screen
    .getAllByText('级别')
    .map((el) => el.parentElement)
    .find((el): el is HTMLElement => Boolean(el && within(el).queryByRole('button', { name: '灾难' })));
  expect(severityGroup).toBeTruthy();
  const group = severityGroup as HTMLElement;
  for (const label of ['全部', '灾难', '严重', '重要', '一般', '信息']) {
    expect(within(group).getByRole('button', { name: label })).toBeInTheDocument();
  }
  expect(within(group).queryByRole('button', { name: '控制信号' })).not.toBeInTheDocument();

  const badge = screen.getAllByText('灾难').find((el) => el.getAttribute('data-severity') === 'disaster');
  expect(badge).toBeTruthy();
  expect(badge).toHaveAttribute('data-severity', 'disaster');
  expect(badge).toHaveAttribute('title', 'severity: disaster');

  await userEvent.click(within(group).getByRole('button', { name: '重要' }));
  await waitFor(() =>
    expect(queries.some((q) => q.includes('severity=important'))).toBe(true),
  );
  expect(screen.getByText(/本页严重及以上/)).toBeInTheDocument();
});

it('clicking clear filters removes severity from the URL and query', async () => {
  const queries: string[] = [];
  server.use(
    http.get('/api/v1/alerts/incidents', ({ request }) => {
      queries.push(new URL(request.url).search);
      return HttpResponse.json({ items: [], total: 0 });
    }),
    http.get('/api/v1/edges', () => HttpResponse.json({ items: [], total: 0 })),
  );

  render(
    <MemoryRouter initialEntries={['/alerts?severity=disaster']}>
      <Alerts />
    </MemoryRouter>,
  );

  const clear = await screen.findByRole('button', { name: '清除筛选' });
  await userEvent.click(clear);
  await waitFor(() => {
    const last = queries[queries.length - 1] ?? '';
    expect(queries.length).toBeGreaterThanOrEqual(2);
    expect(last).not.toContain('severity=');
    expect(last).not.toContain('status=open');
  });
});
