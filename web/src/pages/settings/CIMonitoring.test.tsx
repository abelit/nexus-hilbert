import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';

import { server } from '@/test/msw-server';
import { selectOption } from '@/test/select-option';
import CIMonitoring from './CIMonitoring';

it('shows the internal and external connection managers', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  server.use(
    http.get('/api/v1/federation/ci-types', () =>
      HttpResponse.json({ items: [{ id: 4, name: 'server', alias: '物理机' }], total: 1 }),
    ),
    http.get('/api/v1/observability/monitoring-connections', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items: [
          {
            id: 0,
            provider,
            kind: 'internal',
            name: provider === 'grafana' ? '平台 Grafana' : '平台 Prometheus',
            auth_type: 'none',
            token_set: false,
            password_set: false,
            tls_insecure: false,
            enabled: true,
          },
          ...(provider === 'grafana'
            ? [
                {
                  id: 5,
                  provider,
                  kind: 'external',
                  name: 'external-grafana',
                  base_url: 'https://grafana.example.com/grafana',
                  auth_type: 'bearer',
                  token_set: true,
                  password_set: false,
                  tls_insecure: false,
                  enabled: true,
                },
              ]
            : []),
        ],
        total: provider === 'grafana' ? 2 : 1,
      });
    }),
    http.get('/api/v1/observability/monitoring-connections/health', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
    http.get('/api/v1/observability/ci-links', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items:
          provider === 'grafana'
            ? [
                {
                  id: 11,
                  ci_type_id: 4,
                  provider,
                  enabled: true,
                  priority: 100,
                  connection_id: 5,
                  dashboard_uid: 'dash',
                },
              ]
            : [],
        total: provider === 'grafana' ? 1 : 0,
      });
    }),
  );

  render(
    <MemoryRouter>
      <CIMonitoring />
    </MemoryRouter>,
  );

  await waitFor(() => expect(screen.getAllByText('监控链接').length).toBe(2));
  expect(screen.getByRole('heading', { name: 'Grafana 监控' })).toBeTruthy();
  expect(screen.getByRole('heading', { name: 'Prometheus 监控' })).toBeTruthy();
  expect(screen.getAllByText('external-grafana').length).toBeGreaterThan(0);
  expect(screen.getAllByText('平台内部').length).toBeGreaterThan(0);
  expect(screen.getAllByText('平台 Grafana').length).toBeGreaterThan(0);
  expect(screen.getAllByText('平台 Prometheus').length).toBeGreaterThan(0);
});

it('toggles the internal platform connection', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const toggles: { enabled: boolean }[] = [];
  server.use(
    http.get('/api/v1/federation/ci-types', () =>
      HttpResponse.json({ items: [{ id: 4, name: 'server', alias: '物理机' }], total: 1 }),
    ),
    http.get('/api/v1/observability/monitoring-connections', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items: [
          {
            id: 0,
            provider,
            kind: 'internal',
            name: provider === 'grafana' ? '平台 Grafana' : '平台 Prometheus',
            auth_type: 'none',
            token_set: false,
            password_set: false,
            tls_insecure: false,
            enabled: true,
          },
        ],
        total: 1,
      });
    }),
    http.get('/api/v1/observability/monitoring-connections/health', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
    http.get('/api/v1/observability/ci-links', () => HttpResponse.json({ items: [], total: 0 })),
    http.put('/api/v1/observability/monitoring-connections/platform', async ({ request }) => {
      const body = (await request.json()) as { enabled: boolean };
      toggles.push(body);
      return HttpResponse.json({
        id: 0,
        provider: 'grafana',
        kind: 'internal',
        name: '平台 Grafana',
        auth_type: 'none',
        token_set: false,
        password_set: false,
        tls_insecure: false,
        enabled: body.enabled,
      });
    }),
  );

  render(
    <MemoryRouter>
      <CIMonitoring />
    </MemoryRouter>,
  );

  const user = userEvent.setup();
  const card = (await screen.findByRole('heading', { name: 'Grafana 监控' })).closest('section') as HTMLElement;
  const toggle = within(card).getByRole('switch', { name: '启用 平台 Grafana' });
  await act(async () => {
    await user.click(toggle);
  });

  await waitFor(() => expect(toggles).toEqual([{ enabled: false }]));
});

it('configures the internal platform connection through system settings', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const writes: { key: string; body: { value: string; sensitive?: boolean } }[] = [];
  server.use(
    http.get('/api/v1/federation/ci-types', () =>
      HttpResponse.json({ items: [{ id: 4, name: 'server', alias: '物理机' }], total: 1 }),
    ),
    http.get('/api/v1/observability/monitoring-connections', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items: [
          {
            id: 0,
            provider,
            kind: 'internal',
            name: provider === 'grafana' ? '平台 Grafana' : '平台 Prometheus',
            auth_type: 'none',
            token_set: false,
            password_set: false,
            tls_insecure: false,
            enabled: true,
          },
        ],
        total: 1,
      });
    }),
    http.get('/api/v1/observability/monitoring-connections/health', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
    http.get('/api/v1/observability/ci-links', () => HttpResponse.json({ items: [], total: 0 })),
    http.get('/api/v1/system-settings', ({ request }) => {
      const category = new URL(request.url).searchParams.get('category');
      if (category !== 'grafana') return HttpResponse.json({ items: [], total: 0 });
      return HttpResponse.json({
        items: [
          { category, key: 'root_url', value: 'http://grafana:3000/grafana', sensitive: false, updated_at: '' },
          { category, key: 'sa_token', value: '••••••', sensitive: true, updated_at: '' },
          { category, key: 'org_id', value: '1', sensitive: false, updated_at: '' },
        ],
        total: 3,
      });
    }),
    http.get('/api/v1/system-settings/grafana/sa_token/reveal', () =>
      HttpResponse.json({ value: 'service-account-token' }),
    ),
    http.put('/api/v1/system-settings/:category/:key', async ({ params, request }) => {
      writes.push({ key: String(params.key), body: (await request.json()) as { value: string } });
      return HttpResponse.json({
        category: String(params.category),
        key: String(params.key),
        value: '',
        sensitive: false,
        updated_at: '',
      });
    }),
  );

  render(
    <MemoryRouter>
      <CIMonitoring />
    </MemoryRouter>,
  );

  const user = userEvent.setup();
  const grafanaCard = (await screen.findByRole('heading', { name: 'Grafana 监控' })).closest('section');
  expect(grafanaCard).toBeTruthy();
  const configure = within(grafanaCard as HTMLElement).getByRole('button', { name: '配置' });
  await act(async () => {
    await user.click(configure);
  });
  await screen.findByLabelText('Root URL');
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });

  expect(screen.getByText('配置平台 Grafana')).toBeTruthy();
  expect(screen.getByText(/与 设置 → 集成 共用同一份配置/)).toBeTruthy();

  const rootURL = screen.getByLabelText('Root URL');
  await user.clear(rootURL);
  await user.type(rootURL, 'https://grafana.example.com');
  await act(async () => {
    await user.click(screen.getByRole('button', { name: '保存' }));
  });

  await waitFor(() =>
    expect(writes.some((write) => write.key === 'root_url' && write.body.value === 'https://grafana.example.com')).toBe(true),
  );
  await waitFor(() => expect(screen.queryByText('配置平台 Grafana')).toBeNull());
  expect(writes.some((write) => write.key === 'sa_token')).toBe(false);
});

it('creates a conditioned link with a fixed variable and previews condition results', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const created: Record<string, unknown>[] = [];
  const previews: Record<string, unknown>[] = [];
  let linkItems: Record<string, unknown>[] = [];
  server.use(
    http.get('/api/v1/federation/ci-types', () =>
      HttpResponse.json({ items: [{ id: 4, name: 'vserver', alias: '虚拟机' }], total: 1 }),
    ),
    http.get('/api/v1/observability/monitoring-connections', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items: [
          {
            id: 0,
            provider,
            kind: 'internal',
            name: provider === 'grafana' ? '平台 Grafana' : '平台 Prometheus',
            auth_type: 'none',
            token_set: false,
            password_set: false,
            tls_insecure: false,
            enabled: true,
          },
        ],
        total: 1,
      });
    }),
    http.get('/api/v1/observability/monitoring-connections/health', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
    http.get('/api/v1/observability/ci-links', () =>
      HttpResponse.json({ items: linkItems, total: linkItems.length }),
    ),
    http.get('/api/v1/cmdb/ci-types/4/attributes', () =>
      HttpResponse.json({
        type_id: 4,
        unique_id: 1,
        unique: 'name',
        attributes: [
          { id: 1, name: 'hostname', alias: '主机名' },
          { id: 2, name: 'os', alias: '操作系统' },
        ],
      }),
    ),
    http.get('/api/v1/observability/ci-links/options/grafana-vars', () =>
      HttpResponse.json({ items: ['host', 'theme'], total: 2 }),
    ),
    http.post('/api/v1/observability/ci-links', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      created.push(body);
      const link = { ...body, id: 21 };
      linkItems = [link];
      return HttpResponse.json(link, { status: 201 });
    }),
    http.post('/api/v1/observability/ci-links/preview', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      previews.push(body);
      return HttpResponse.json({ condition_matched: false, matched: 0, reason: 'condition_not_matched' });
    }),
  );

  render(
    <MemoryRouter>
      <CIMonitoring />
    </MemoryRouter>,
  );

  const user = userEvent.setup();
  const card = (await screen.findByRole('heading', { name: 'Grafana 监控' })).closest('section') as HTMLElement;
  await waitFor(() => expect(within(card).getAllByRole('button', { name: /新建链接/ }).length).toBeGreaterThan(0));
  await act(async () => {
    await user.click(within(card).getAllByRole('button', { name: /新建链接/ })[0]);
  });

  const uid = await screen.findByLabelText('Dashboard UID');
  await user.type(uid, 'linux-dash');

  await act(async () => {
    await user.click(screen.getByRole('button', { name: '添加条件' }));
  });
  await user.type(screen.getByLabelText('条件属性'), 'os');
  await user.type(screen.getByLabelText('条件值'), 'linux');

  await selectOption(screen.getByRole('combobox', { name: '映射来源' }), '固定值');
  await user.type(screen.getByLabelText('固定值'), 'dark');
  await user.type(screen.getByLabelText('变量名'), 'theme');
  await user.keyboard('{Escape}');

  await act(async () => {
    await user.click(screen.getByRole('button', { name: '添加原生查询参数行' }));
  });
  await user.type(screen.getByLabelText('参数名'), 'theme');
  await user.keyboard('{Escape}');
  const fixedValues = screen.getAllByLabelText('固定值');
  await user.type(fixedValues[fixedValues.length - 1], 'light');

  await user.type(screen.getByLabelText('预览用 CI ID'), '7');
  await act(async () => {
    await user.click(screen.getByRole('button', { name: '预览命中' }));
  });
  await waitFor(() => expect(screen.getByText(/条件未命中/)).toBeTruthy());
  expect(previews[0]).toMatchObject({
    ci_id: 7,
    conditions: [{ attribute: 'os', op: 'eq', value: 'linux' }],
    url_params: [{ name: 'theme', value: 'light' }],
    var_mapping: [{ value: 'dark', var_name: 'theme' }],
  });

  await act(async () => {
    await user.click(screen.getByRole('button', { name: '保存' }));
  });
  await waitFor(() => expect(created).toHaveLength(1));
  expect(created[0]).toMatchObject({
    provider: 'grafana',
    ci_type_id: 4,
    dashboard_uid: 'linux-dash',
    conditions: [{ attribute: 'os', op: 'eq', value: 'linux' }],
    url_params: [{ name: 'theme', value: 'light' }],
    var_mapping: [{ value: 'dark', var_name: 'theme' }],
  });

  // The saved row shows the condition summary and edits go through the id route.
  await waitFor(() => expect(screen.getByText('os = linux')).toBeTruthy());
  expect(screen.getByText(/var-theme ← dark/)).toBeTruthy();
  expect(screen.getByText('theme=light')).toBeTruthy();
});

it('edits and deletes condition links by id', async () => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  const updates: { id: string; body: Record<string, unknown> }[] = [];
  const deletes: string[] = [];
  let linkItems: Record<string, unknown>[] = [
    {
      id: 11,
      ci_type_id: 4,
      provider: 'grafana',
      enabled: true,
      priority: 10,
      connection_id: 0,
      dashboard_uid: 'dash',
      conditions: [{ attribute: 'os', op: 'eq', value: 'linux' }],
      var_mapping: [{ ci_attribute: 'hostname', var_name: 'host' }],
    },
  ];
  server.use(
    http.get('/api/v1/federation/ci-types', () =>
      HttpResponse.json({ items: [{ id: 4, name: 'vserver', alias: '虚拟机' }], total: 1 }),
    ),
    http.get('/api/v1/observability/monitoring-connections', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      return HttpResponse.json({
        items: [
          {
            id: 0,
            provider,
            kind: 'internal',
            name: provider === 'grafana' ? '平台 Grafana' : '平台 Prometheus',
            auth_type: 'none',
            token_set: false,
            password_set: false,
            tls_insecure: false,
            enabled: true,
          },
        ],
        total: 1,
      });
    }),
    http.get('/api/v1/observability/monitoring-connections/health', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
    http.get('/api/v1/observability/ci-links', ({ request }) => {
      const provider = new URL(request.url).searchParams.get('provider');
      const items = provider === 'grafana' ? linkItems : [];
      return HttpResponse.json({ items, total: items.length });
    }),
    http.get('/api/v1/observability/ci-links/options/grafana-vars', () =>
      HttpResponse.json({ items: ['host'], total: 1 }),
    ),
    http.get('/api/v1/cmdb/ci-types/4/attributes', () =>
      HttpResponse.json({ type_id: 4, unique_id: 1, unique: 'name', attributes: [{ id: 1, name: 'hostname' }] }),
    ),
    http.put('/api/v1/observability/ci-links/:id', async ({ params, request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      updates.push({ id: String(params.id), body });
      const updated = { ...linkItems[0], ...body, id: 11 };
      linkItems = [updated];
      return HttpResponse.json(updated);
    }),
    http.delete('/api/v1/observability/ci-links/:id', ({ params }) => {
      deletes.push(String(params.id));
      linkItems = [];
      return new HttpResponse(null, { status: 204 });
    }),
  );

  render(
    <MemoryRouter>
      <CIMonitoring />
    </MemoryRouter>,
  );

  const user = userEvent.setup();
  const card = (await screen.findByRole('heading', { name: 'Grafana 监控' })).closest('section') as HTMLElement;
  await waitFor(() => expect(within(card).getByText('os = linux')).toBeTruthy());

  await act(async () => {
    await user.click(within(card).getByRole('button', { name: '编辑' }));
  });
  const uid = await screen.findByLabelText('Dashboard UID');
  await user.clear(uid);
  await user.type(uid, 'dash-2');
  await act(async () => {
    await user.click(screen.getByRole('button', { name: '保存' }));
  });
  await waitFor(() => expect(updates).toHaveLength(1));
  expect(updates[0].id).toBe('11');
  expect(updates[0].body).toMatchObject({
    dashboard_uid: 'dash-2',
    priority: 10,
    conditions: [{ attribute: 'os', op: 'eq', value: 'linux' }],
  });

  await waitFor(() => expect(within(card).getByText(/dash-2/)).toBeTruthy());
  await act(async () => {
    await user.click(within(card).getByRole('button', { name: '删除' }));
  });
  const confirm = await screen.findByRole('button', { name: '确认' });
  await act(async () => {
    await user.click(confirm);
  });
  await waitFor(() => expect(deletes).toEqual(['11']));
});
