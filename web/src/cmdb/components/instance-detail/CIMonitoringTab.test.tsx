import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';

import { server } from '@/test/msw-server';
import { CIMonitoringTab } from './CIMonitoringTab';

it('renders the Grafana link and filtered Prometheus alerts', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/observability/ci/7/grafana', () =>
      HttpResponse.json({
        configured: true,
        uid: 'dash',
        slug: 'detail',
        open_mode: 'link',
        vars: { device_id: 'web-1' },
      }),
    ),
    http.get('/api/v1/observability/ci/7/alerts', () =>
      HttpResponse.json({
        configured: true,
        total: 1,
        labels: { host: 'web-1' },
        alerts: [
          {
            labels: { alertname: 'DiskFull', severity: 'critical', host: 'web-1' },
            state: 'firing',
            active_at: new Date().toISOString(),
          },
        ],
      }),
    ),
  );

  render(<CIMonitoringTab ciID={7} />);

  await waitFor(() => expect(screen.getByRole('tab', { name: /Grafana 仪表盘/ })).toBeInTheDocument());
  expect(screen.getByRole('tab', { name: /Prometheus 告警/ })).toHaveTextContent('1');
  expect(screen.getByRole('button', { name: /打开监控看板/ })).toBeInTheDocument();
  expect(screen.queryByTitle('Grafana 仪表盘')).not.toBeInTheDocument();
  expect(screen.queryByText('Prometheus 活动告警')).not.toBeInTheDocument();

  const user = userEvent.setup();
  await act(async () => {
    await user.click(screen.getByRole('tab', { name: /Prometheus 告警/ }));
  });
  await waitFor(() => expect(screen.getByText('Prometheus 活动告警')).toBeInTheDocument());
  expect(screen.getByText('DiskFull')).toBeInTheDocument();
  expect(screen.getByText('critical')).toBeInTheDocument();
});

it('renders a single configured source without inner tabs', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/observability/ci/7/grafana', () =>
      HttpResponse.json({ configured: false, reason: 'not_configured' }),
    ),
    http.get('/api/v1/observability/ci/7/alerts', () =>
      HttpResponse.json({
        configured: true,
        total: 1,
        alerts: [
          {
            labels: { alertname: 'DiskFull', severity: 'critical' },
            state: 'firing',
            active_at: new Date().toISOString(),
          },
        ],
      }),
    ),
  );

  render(<CIMonitoringTab ciID={7} />);

  await waitFor(() => expect(screen.getByText('Prometheus 活动告警')).toBeInTheDocument());
  expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
  expect(screen.getByText('DiskFull')).toBeInTheDocument();
});

it('embeds the Grafana dashboard in an iframe when open_mode is embed', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/observability/ci/7/grafana', () =>
      HttpResponse.json({
        configured: true,
        kind: 'external',
        root_url: 'https://grafana.aiops.cgzair.com',
        uid: 'rYdddlPWo',
        slug: 'linux-dashboard',
        open_mode: 'embed',
        vars: { name: 'vm-01' },
      }),
    ),
    http.get('/api/v1/observability/ci/7/alerts', () =>
      HttpResponse.json({ configured: true, total: 0, alerts: [] }),
    ),
  );

  render(<CIMonitoringTab ciID={7} />);

  const frame = await screen.findByTitle('Grafana 仪表盘');
  expect(frame.tagName).toBe('IFRAME');
  expect(frame).toHaveAttribute(
    'src',
    'https://grafana.aiops.cgzair.com/d/rYdddlPWo/linux-dashboard?from=now-6h&to=now&var-name=vm-01&theme=dark',
  );
  expect(screen.getByRole('button', { name: /新窗口打开/ })).toBeInTheDocument();
});

it('explains when enabled rules exist but none match this instance', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/observability/ci/7/grafana', () =>
      HttpResponse.json({ configured: false, reason: 'no_matching_link' }),
    ),
    http.get('/api/v1/observability/ci/7/alerts', () =>
      HttpResponse.json({ configured: false, reason: 'no_matching_link', total: 0, alerts: [] }),
    ),
  );

  render(<CIMonitoringTab ciID={7} />);

  await waitFor(() => expect(screen.getByText('当前实例未匹配监控规则')).toBeInTheDocument());
  expect(screen.getByText(/检查匹配条件、优先级或默认链接/)).toBeInTheDocument();
});

it('passes configured native params and lets them override theme', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/observability/ci/7/grafana', () =>
      HttpResponse.json({
        configured: true,
        kind: 'external',
        root_url: 'https://grafana.aiops.cgzair.com',
        uid: 'IV0hu1m7z',
        slug: 'windows-dashboard',
        open_mode: 'embed',
        vars: { name: 'win-01' },
        params: { theme: 'light', kiosk: '1' },
      }),
    ),
    http.get('/api/v1/observability/ci/7/alerts', () =>
      HttpResponse.json({ configured: true, total: 0, alerts: [] }),
    ),
  );

  render(<CIMonitoringTab ciID={7} />);

  const frame = await screen.findByTitle('Grafana 仪表盘');
  expect(frame).toHaveAttribute(
    'src',
    'https://grafana.aiops.cgzair.com/d/IV0hu1m7z/windows-dashboard?from=now-6h&to=now&var-name=win-01&theme=light&kiosk=1',
  );
});

it('uses the resolved Hilbert theme preference for the Grafana theme param', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  localStorage.setItem('nexus-hilbert-theme-preference', 'light');
  try {
    server.use(
      http.get('/api/v1/observability/ci/7/grafana', () =>
        HttpResponse.json({
          configured: true,
          kind: 'external',
          root_url: 'https://grafana.aiops.cgzair.com',
          uid: 'IV0hu1m7z',
          slug: 'windows-dashboard',
          open_mode: 'embed',
        }),
      ),
      http.get('/api/v1/observability/ci/7/alerts', () =>
        HttpResponse.json({ configured: true, total: 0, alerts: [] }),
      ),
    );

    render(<CIMonitoringTab ciID={7} />);

    const frame = await screen.findByTitle('Grafana 仪表盘');
    expect(frame.getAttribute('src')).toContain('theme=light');
  } finally {
    localStorage.removeItem('nexus-hilbert-theme-preference');
  }
});
