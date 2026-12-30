import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it, vi } from 'vitest';
import { server } from '@/test/msw-server';
import AlertRulesPage from './AlertRules';

vi.mock('@/store/me', () => ({ usePermissions: () => ({ isAdmin: true }) }));

it('saves a built-in PromQL rule without changing its scope or adding a CPU threshold', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const input = {
    rule_key: 'prom_ingest_fail', kind: 'metric_raw', name: 'Prom 写入失败',
    scope_type: 'monitoring_pipeline', join_mode: 'all', severity: 'critical', enabled: true,
    spec: { expr: 'increase(prom_write_total{result="fail"}[5m]) >= 5' },
    labels: { team: 'platform' },
  };
  const rule = { ...input, id: 6, source_type: 'ongrid_builtin' };
  let saved: unknown;
  server.use(
    http.get('/api/v1/alert-rules', () => HttpResponse.json({ items: [rule], total: 1 })),
    http.get('/api/v1/alerts/runtime-info', () => HttpResponse.json({})),
    http.get('/api/v1/notification-channels', () => HttpResponse.json({ items: [], total: 0 })),
    http.put('/api/v1/alert-rules/6', async ({ request }) => {
      saved = await request.json();
      return HttpResponse.json(rule);
    }),
  );

  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><AlertRulesPage /></MemoryRouter>);
  fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
  fireEvent.click(screen.getByRole('button', { name: '保存' }));

  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  expect(saved).toMatchObject(input);
  expect(saved).not.toHaveProperty('conditions');
});

it('shows five business severity options and keeps warning as the create default', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/alert-rules', () => HttpResponse.json({ items: [], total: 0 })),
    http.get('/api/v1/alerts/runtime-info', () => HttpResponse.json({})),
    http.get('/api/v1/notification-channels', () => HttpResponse.json({ items: [], total: 0 })),
  );
  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><AlertRulesPage /></MemoryRouter>);
  fireEvent.click(await screen.findByRole('button', { name: /新建规则|New rule/ }));
  const dialog = await screen.findByRole('dialog');
  const withinDialog = within(dialog);
  for (const label of ['灾难', '严重', '重要', '一般', '信息']) {
    expect(withinDialog.getByRole('button', { name: label })).toBeInTheDocument();
  }
  expect(withinDialog.getByRole('button', { name: '一般' })).toHaveAttribute('aria-pressed', 'true');
  expect(withinDialog.getByRole('button', { name: '灾难' })).toHaveAttribute('aria-pressed', 'false');
  expect(withinDialog.queryByRole('button', { name: '控制信号' })).not.toBeInTheDocument();
});

it('maps a legacy error severity to the important option when editing', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const rule = {
    id: 10, rule_key: 'legacy_rule', kind: 'metric_raw', name: 'Legacy',
    scope_type: 'global', join_mode: 'all', severity: 'error', enabled: true,
    spec: { expr: 'up == 0' },
  };
  server.use(
    http.get('/api/v1/alert-rules', () => HttpResponse.json({ items: [rule], total: 1 })),
    http.get('/api/v1/alerts/runtime-info', () => HttpResponse.json({})),
    http.get('/api/v1/notification-channels', () => HttpResponse.json({ items: [], total: 0 })),
  );
  render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><AlertRulesPage /></MemoryRouter>);
  fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByRole('button', { name: '重要' })).toHaveAttribute('aria-pressed', 'true');
});
