import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';

import { server } from '@/test/msw-server';
import { selectOption } from '@/test/select-option';
import { AlertBindingsCard, generateAlertColumnKey, planAlertColumnSync, sha1Hex } from './AlertBindingsCard';
import { AlertBindingPreview } from './AlertBindingPreview';
import type { AlertBindingDefinition, AlertBindingView } from '@/api/alertBindings';
import type { DisplayColumn } from '@/api/federation';

const LONG_FIELD = 'textField_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ';

function bindingRow(overrides: Partial<AlertBindingView> = {}): AlertBindingView {
  return {
    key: 'default',
    name: '生产告警工单',
    enabled: true,
    priority: 10,
    active_version: 2,
    updated_at: '2026-12-21T08:00:00Z',
    ...overrides,
  };
}

function sampleDefinition(): AlertBindingDefinition {
  return {
    match: { receiver: 'yida-cgzair', labels: [] },
    target: { app: 'cgzair_prod', form_uuid: 'FORM-XXXX' },
    fields: [
      { field: 'textField_Title', label: '告警标题', label_en: 'Alert title', type: 'text', path: 'annotations.title' },
      { field: 'dateField_Time', label: '告警时间', label_en: 'Alert time', type: 'timestamp', path: 'startsAt' },
      { field: LONG_FIELD, label: '长字段', label_en: 'Long field', type: 'text', path: 'labels.host' },
    ],
    events: { fired: { action: 'start_instance' }, resolved: { action: 'update_instance' } },
    display: {
      federation_kind: 'external_alert',
      path_prefix: '',
      columns: [
        { column_key: '', field: 'textField_Title', label_zh: '告警标题', label_en: 'Alert title', render: '' },
        { column_key: 'alert_custom', field: 'dateField_Time', label_zh: '告警时间', label_en: 'Alert time', render: '' },
        { column_key: '', field: LONG_FIELD, label_zh: '长字段', label_en: 'Long field', render: '' },
      ],
    },
  };
}

function existingColumns(): DisplayColumn[] {
  return [
    { key: 'status', kind: 'builtin', path: 'status', render: 'badge', visible: true, position: 0 },
    { key: 'alert_old', kind: 'custom', path: 'old.path', render: 'text', label_en: 'Old', visible: true, position: 1 },
    { key: 'owner', kind: 'custom', path: 'form_data.owner', render: 'text', label_zh: '负责人', label_en: 'Owner', visible: true, position: 2 },
  ];
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  // Default detail response so background sync-availability probes stay quiet;
  // individual tests override this with server.use when they need a detail.
  server.use(
    http.get('/api/v1/alert-bindings/:key', () =>
      HttpResponse.json({ error: 'not found' }, { status: 404 }),
    ),
    http.get('/api/v1/alert-bindings/sample-sources', () =>
      HttpResponse.json({ items: [], total: 0 }),
    ),
  );
});

it('computes sha1 and deterministic alert column keys with lowercase and 64-char bound', () => {
  expect(sha1Hex('abc')).toBe('a9993e364706816aba3e25717850c26c9cd0d89d');
  expect(generateAlertColumnKey('default', 'textField_Title')).toBe(
    `alert_default_textfield_title${sha1Hex('default:textField_Title').slice(0, 8)}`,
  );
  const long = generateAlertColumnKey('default', LONG_FIELD);
  expect(long.length).toBeLessThanOrEqual(64);
  expect(long).toBe(long.toLowerCase());
  expect(long).toMatch(/^alert_[a-z0-9_-]+$/);
  expect(long.endsWith(sha1Hex(`default:${LONG_FIELD}`).slice(0, 8))).toBe(true);
});

it('derives default column path prefixes per binding key and federation kind', () => {
  const def = sampleDefinition();
  const single = (bindingKey: string, kind: 'external_alert' | 'itsm_ticket', pathPrefix = '') =>
    planAlertColumnSync(
      {
        key: bindingKey,
        definition: { ...def, display: { federation_kind: kind, path_prefix: pathPrefix, columns: [def.display!.columns![0]] } },
      },
      [],
    );

  const legacy = single('default', 'external_alert');
  expect(legacy.ok).toBe(true);
  if (legacy.ok) {
    expect(legacy.columns[0].path).toBe('notify_data.yida_flow.data.textField_Title');
    expect(legacy.columns[0].render).toBe('text');
  }

  // Backend fieldPathRE in internal/manager/biz/federation/rules.go accepts
  // hyphens in segments and digit-leading nested segments, so these planned
  // paths pass ValidateColumns / ValidFieldPath.
  const multi = single('cgzair-prod-alerts', 'external_alert');
  expect(multi.ok).toBe(true);
  if (multi.ok) {
    expect(multi.columns[0].path).toBe(
      'notify_data.yida_flow_bindings.cgzair-prod-alerts.data.textField_Title',
    );
  }

  const digitLead = single('2prod-alerts', 'external_alert');
  expect(digitLead.ok).toBe(true);
  if (digitLead.ok) {
    expect(digitLead.columns[0].path).toBe(
      'notify_data.yida_flow_bindings.2prod-alerts.data.textField_Title',
    );
  }

  const ticket = single('cgzair-prod-alerts', 'itsm_ticket');
  expect(ticket.ok).toBe(true);
  if (ticket.ok) {
    expect(ticket.columns[0].path).toBe('form_data.data.textField_Title');
  }

  const ticketDefault = single('default', 'itsm_ticket');
  expect(ticketDefault.ok).toBe(true);
  if (ticketDefault.ok) {
    expect(ticketDefault.columns[0].path).toBe('form_data.data.textField_Title');
  }

  const explicit = single('cgzair-prod-alerts', 'external_alert', 'custom.prefix');
  expect(explicit.ok).toBe(true);
  if (explicit.ok) {
    expect(explicit.columns[0].path).toBe('custom.prefix.textField_Title');
  }
});

it('lists bindings with key, name, priority, current version and updated_at', async () => {
  server.use(
    http.get('/api/v1/alert-bindings', () =>
      HttpResponse.json({
        items: [
          bindingRow(),
          bindingRow({ key: 'cgzair-prod', name: '生产表单', enabled: false, priority: 5, active_version: 0 }),
        ],
        total: 2,
      }),
    ),
  );

  render(<AlertBindingsCard />);

  expect(await screen.findByText('生产告警工单')).toBeInTheDocument();
  expect(screen.getByText('default')).toBeInTheDocument();
  expect(screen.getByText('生产表单')).toBeInTheDocument();
  expect(screen.getByText('v2')).toBeInTheDocument();
  expect(screen.getByText('未发布')).toBeInTheDocument();
  expect(screen.getByText('10')).toBeInTheDocument();
  const switches = screen.getAllByRole('switch', { name: '启用' });
  expect(switches[0]).toBeChecked();
  expect(switches[1]).not.toBeChecked();
});

it('toggles enabled via PUT and refreshes the list', async () => {
  let enabled = true;
  let putBody: unknown = null;
  let getCount = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => {
      getCount += 1;
      return HttpResponse.json({ items: [bindingRow({ enabled })], total: 1 });
    }),
    http.put('/api/v1/alert-bindings/default', async ({ request }) => {
      putBody = await request.json();
      const body = putBody as { enabled?: boolean };
      if (typeof body.enabled === 'boolean') enabled = body.enabled;
      return HttpResponse.json(bindingRow({ enabled }));
    }),
  );

  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  expect(getCount).toBe(1);

  fireEvent.click(screen.getByRole('switch', { name: '启用' }));

  await waitFor(() => expect(putBody).toEqual({ enabled: false }));
  await waitFor(() => expect(getCount).toBeGreaterThanOrEqual(2));
  await waitFor(() => expect(screen.getByRole('switch', { name: '启用' })).not.toBeChecked());
});

it('publishes a binding after confirmation and refreshes', async () => {
  let publishCalls = 0;
  let getCount = 0;
  let activeVersion = 1;

  server.use(
    http.get('/api/v1/alert-bindings', () => {
      getCount += 1;
      return HttpResponse.json({ items: [bindingRow({ active_version: activeVersion })], total: 1 });
    }),
    http.post('/api/v1/alert-bindings/default/publish', () => {
      publishCalls += 1;
      activeVersion = 2;
      return HttpResponse.json({ key: 'default', version: 2 });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  expect(screen.getByText('v1')).toBeInTheDocument();

  await user.click(screen.getByRole('button', { name: '发布' }));
  await user.click(await screen.findByRole('button', { name: '确认' }));

  await waitFor(() => expect(publishCalls).toBe(1));
  await waitFor(() => expect(getCount).toBeGreaterThanOrEqual(2));
  expect(await screen.findByText('v2')).toBeInTheDocument();
});

it('lists versions and rolls back to an older version after confirmation', async () => {
  let rollbackBody: unknown = null;
  let getCount = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => {
      getCount += 1;
      return HttpResponse.json({ items: [bindingRow()], total: 1 });
    }),
    http.get('/api/v1/alert-bindings/default/versions', () =>
      HttpResponse.json({
        items: [
          { version: 2, published_by: 1, published_at: '2026-12-21T08:00:00Z' },
          { version: 1, published_by: 1, published_at: '2026-12-20T08:00:00Z' },
        ],
        total: 2,
      }),
    ),
    http.post('/api/v1/alert-bindings/default/rollback', async ({ request }) => {
      rollbackBody = await request.json();
      return HttpResponse.json({ key: 'default', active_version: 1 });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  await user.click(screen.getByRole('button', { name: '版本' }));
  expect(await screen.findByRole('button', { name: '回滚到版本 1' })).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '回滚到版本 1' }));
  await user.click(await screen.findByRole('button', { name: '确认' }));

  await waitFor(() => expect(rollbackBody).toEqual({ version: 1 }));
  await waitFor(() => expect(getCount).toBeGreaterThanOrEqual(2));
});

it('syncs alert display columns, keeping non-alert columns and dropping stale alert_ columns', async () => {
  const definition = sampleDefinition();
  let savedColumns: DisplayColumn[] | null = null;
  let requestedKind: string | null = null;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/federation/columns', ({ request }) => {
      requestedKind = new URL(request.url).searchParams.get('kind');
      return HttpResponse.json({ items: existingColumns(), total: existingColumns().length });
    }),
    http.put('/api/v1/federation/columns', async ({ request }) => {
      savedColumns = (await request.json()) as DisplayColumn[];
      return HttpResponse.json({ items: savedColumns, total: savedColumns.length });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  await user.click(screen.getByRole('button', { name: '从告警映射同步展示列' }));

  await waitFor(() => expect(savedColumns).not.toBeNull());
  expect(requestedKind).toBe('external_alert');
  // Only the 3 derived alert_ columns are reported as synced; preserved
  // non-alert columns (status, owner) must not inflate the count.
  await waitFor(() =>
    expect(screen.getByRole('status')).toHaveTextContent('已同步 3 列到 external_alert'),
  );
  const columns = savedColumns as unknown as DisplayColumn[];
  const keys = columns.map((column) => column.key);

  expect(keys).toEqual([
    'status',
    'owner',
    expect.stringMatching(/^alert_default_textfield_title[0-9a-f]{8}$/),
    'alert_custom',
    expect.any(String),
  ]);
  expect(keys).not.toContain('alert_old');
  expect(keys[2]).toBe(`alert_default_textfield_title${sha1Hex('default:textField_Title').slice(0, 8)}`);
  expect(keys[4].length).toBeLessThanOrEqual(64);
  expect(keys[4]).toBe(keys[4].toLowerCase());
  expect(keys[4].endsWith(sha1Hex(`default:${LONG_FIELD}`).slice(0, 8))).toBe(true);

  expect(columns[0]).toMatchObject({ key: 'status', kind: 'builtin' });
  expect(columns[1]).toMatchObject({ key: 'owner', kind: 'custom', path: 'form_data.owner' });

  expect(columns[2]).toMatchObject({
    kind: 'custom',
    path: 'notify_data.yida_flow.data.textField_Title',
    render: 'text',
    label_zh: '告警标题',
    label_en: 'Alert title',
    visible: true,
    position: 2,
  });
  expect(columns[3]).toMatchObject({
    kind: 'custom',
    path: 'notify_data.yida_flow.data.dateField_Time',
    render: 'time',
    label_zh: '告警时间',
    label_en: 'Alert time',
    visible: true,
    position: 3,
  });
  expect(columns[4]).toMatchObject({
    kind: 'custom',
    path: `notify_data.yida_flow.data.${LONG_FIELD}`,
    render: 'text',
    visible: true,
    position: 4,
  });
});

it('rejects column sync above 64 columns naming the excess and does not save', async () => {
  const existing: DisplayColumn[] = Array.from({ length: 63 }, (_, index) => ({
    key: `col_${index}`,
    kind: 'custom' as const,
    path: `form_data.col_${index}`,
    render: 'text' as const,
    label_en: `Col ${index}`,
    visible: true,
    position: index,
  }));
  const definition: AlertBindingDefinition = {
    ...sampleDefinition(),
    fields: [
      { field: 'f1', type: 'text' },
      { field: 'f2', type: 'text' },
      { field: 'f3', type: 'text' },
    ],
    display: {
      federation_kind: 'external_alert',
      columns: [
        { column_key: 'alert_a', field: 'f1', render: 'text' },
        { column_key: 'alert_b', field: 'f2', render: 'text' },
        { column_key: 'alert_c', field: 'f3', render: 'text' },
      ],
    },
  };
  let putColumnsCalls = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/federation/columns', () => HttpResponse.json({ items: existing, total: existing.length })),
    http.put('/api/v1/federation/columns', () => {
      putColumnsCalls += 1;
      return HttpResponse.json({ items: [], total: 0 });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  await user.click(screen.getByRole('button', { name: '从告警映射同步展示列' }));

  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('64');
  expect(alert).toHaveTextContent('alert_b');
  expect(alert).toHaveTextContent('alert_c');
  expect(putColumnsCalls).toBe(0);
});

it('previews a binding and renders form_data_json, per-alert errors and warnings', async () => {
  const definition = sampleDefinition();
  const payload = {
    receiver: 'yida-cgzair',
    alerts: [{ status: 'firing', labels: { severity: 'critical' }, annotations: { title: 'CPU high' }, fingerprint: 'fp-1' }],
  };
  let previewBody: unknown = null;

  server.use(
    http.post('/api/v1/alert-bindings/preview', async ({ request }) => {
      previewBody = await request.json();
      return HttpResponse.json({
        results: [
          {
            alert_index: 0,
            fingerprint: 'fp-1',
            matched: true,
            form_data_json: '{"textField_title":"CPU high"}',
            errors: [],
          },
          {
            alert_index: 1,
            fingerprint: 'fp-2',
            matched: true,
            form_data_json: '{}',
            errors: [{ field: 'textField_owner', reason: 'required value missing' }],
          },
        ],
        warnings: ['duplicate field textField_x'],
      });
    }),
  );

  render(<AlertBindingPreview definition={definition} />);
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify(payload) },
  });
  fireEvent.click(screen.getByRole('button', { name: '预览' }));

  expect(await screen.findByText('{"textField_title":"CPU high"}')).toBeInTheDocument();
  expect(previewBody).toEqual({ binding: definition, payload });
  expect(screen.getByText(/textField_owner/)).toHaveTextContent('required value missing');
  expect(screen.getByText(/duplicate field textField_x/)).toBeInTheDocument();
});

it('renders a non-string form_data_json preview value without crashing', async () => {
  server.use(
    http.post('/api/v1/alert-bindings/preview', () =>
      HttpResponse.json({
        results: [
          {
            alert_index: 0,
            fingerprint: 'fp-object',
            matched: true,
            form_data_json: { textField_title: 'CPU high' },
            errors: [],
          },
        ],
        warnings: [],
      }),
    ),
  );

  render(<AlertBindingPreview definition={sampleDefinition()} />);
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ receiver: 'r', alerts: [] }) },
  });
  fireEvent.click(screen.getByRole('button', { name: '预览' }));

  expect(await screen.findByText('{"textField_title":"CPU high"}')).toBeInTheDocument();
});

it('previews field errors returned as 400', async () => {
  server.use(
    http.post('/api/v1/alert-bindings/preview', () =>
      HttpResponse.json(
        {
          message: '映射校验失败',
          errors: [{ field: 'fields[0].type', reason: 'unknown type "bogus"' }],
        },
        { status: 400 },
      ),
    ),
  );

  render(<AlertBindingPreview definition={sampleDefinition()} />);
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ receiver: 'r', alerts: [] }) },
  });
  fireEvent.click(screen.getByRole('button', { name: '预览' }));

  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('映射校验失败');
  expect(alert).toHaveTextContent('fields[0].type');
  expect(alert).toHaveTextContent('unknown type "bogus"');
});

it('prompts and disables preview when Morse connection is not configured (409)', async () => {
  server.use(
    http.post('/api/v1/alert-bindings/preview', () =>
      HttpResponse.json(
        { error: 'morse connection is not configured', code: 'morse_connection_not_configured' },
        { status: 409 },
      ),
    ),
  );

  render(<AlertBindingPreview definition={sampleDefinition()} />);
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ receiver: 'r', alerts: [] }) },
  });
  fireEvent.click(screen.getByRole('button', { name: '预览' }));

  expect(await screen.findByText('请先在外部数据源配置 nexus-morse 告警源连接')).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('button', { name: '预览' })).toBeDisabled());
});

it('ignores incomplete mapping rows without a target field during preview and save', async () => {
  const definition: AlertBindingDefinition = {
    ...sampleDefinition(),
    fields: [
      ...(sampleDefinition().fields ?? []),
      { field: '', label: '', type: 'text', path: 'labels.ci_product_ops_owner_userid' },
    ],
  };
  let previewBody: { binding: AlertBindingDefinition } | null = null;
  let putBody: { draft?: AlertBindingDefinition } | null = null;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({ apps: ['cgzair_prod'], templates: [], field_types: ['text'], timestamp_actions: [] }),
    ),
    http.post('/api/v1/alert-bindings/preview', async ({ request }) => {
      previewBody = (await request.json()) as { binding: AlertBindingDefinition };
      return HttpResponse.json({ results: [], warnings: [] });
    }),
    http.put('/api/v1/alert-bindings/default', async ({ request }) => {
      putBody = (await request.json()) as { draft?: AlertBindingDefinition };
      return HttpResponse.json(bindingRow());
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));

  expect(await screen.findByText(/1 条映射未选择目标宜搭字段/)).toBeInTheDocument();
  expect(
    screen.getByText('请选择目标宜搭字段，否则该行会被忽略'),
  ).toBeInTheDocument();

  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ alerts: [{ labels: { alertname: 'X' } }] }) },
  });
  await user.click(screen.getByRole('button', { name: '预览' }));
  await waitFor(() => expect(previewBody).not.toBeNull());
  expect(previewBody!.binding.fields).toHaveLength(3);

  await user.click(screen.getByRole('button', { name: '保存草稿' }));
  await waitFor(() => expect(putBody).not.toBeNull());
  expect(putBody!.draft?.fields).toHaveLength(3);
});

it('lets the editor choose which sample alerts are previewed and test-sent', async () => {
  const definition = sampleDefinition();
  const payload = {
    receiver: 'yida-cgzair',
    status: 'firing',
    alerts: [
      {
        status: 'firing',
        labels: { alertname: 'FirstAlert' },
        annotations: { title: 'First title' },
        fingerprint: 'fp-1',
        startsAt: '2026-12-22T08:00:00Z',
      },
      {
        status: 'firing',
        labels: { alertname: 'SecondAlert' },
        annotations: { title: 'Second title' },
        fingerprint: 'fp-2',
        startsAt: '2026-12-22T09:00:00Z',
      },
    ],
  };
  type Captured = { payload: { alerts: Array<{ labels?: { alertname?: string } }> } };
  let previewBody: Captured | null = null;
  let testBody: Captured | null = null;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({ apps: ['cgzair_prod'], templates: [], field_types: ['text'], timestamp_actions: [] }),
    ),
    http.post('/api/v1/alert-bindings/preview', async ({ request }) => {
      previewBody = (await request.json()) as Captured;
      return HttpResponse.json({ results: [], warnings: [] });
    }),
    http.post('/api/v1/alert-bindings/default/test-send', async ({ request }) => {
      testBody = (await request.json()) as Captured;
      return HttpResponse.json({
        binding_key: 'default',
        binding_version: 2,
        results: [{ alert_id: 'alert-2', form_instance_id: 'inst-2', notify_status: 'success' }],
      });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  const textarea = await screen.findByLabelText('Alertmanager 载荷 JSON');
  fireEvent.change(textarea, { target: { value: JSON.stringify(payload) } });

  expect(await screen.findByText('已选 1 / 2')).toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: /选择告警 1/ })).toBeChecked();
  expect(screen.getByRole('checkbox', { name: /选择告警 2/ })).not.toBeChecked();

  await user.click(screen.getByRole('button', { name: '预览' }));
  await waitFor(() => expect(previewBody).not.toBeNull());
  expect(previewBody!.payload.alerts).toHaveLength(1);
  expect(previewBody!.payload.alerts[0].labels?.alertname).toBe('FirstAlert');

  await user.click(screen.getByRole('checkbox', { name: /选择告警 2/ }));
  expect(await screen.findByText('已选 2 / 2')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '清空' }));
  expect(await screen.findByText('已选 0 / 2')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: '预览' })).toBeDisabled();
  expect(screen.getByRole('button', { name: '测试发送' })).toBeDisabled();
  expect(await screen.findByText('请至少选择一条告警')).toBeInTheDocument();

  await user.click(screen.getByRole('checkbox', { name: /选择告警 2/ }));
  expect(await screen.findByText('已选 1 / 2')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '测试发送' }));
  expect(await screen.findByText(/1 条告警/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '确认' }));
  expect(await screen.findByText(/inst-2/)).toBeInTheDocument();
  expect(testBody!.payload.alerts).toHaveLength(1);
  expect(testBody!.payload.alerts[0].labels?.alertname).toBe('SecondAlert');
});

it('warns when test send returns no delivery results', async () => {
  render(
    <AlertBindingPreview
      definition={sampleDefinition()}
      testSend={{
        publishedVersion: 2,
        onSend: async () => ({ binding_key: 'default', binding_version: 2, results: [] }),
      }}
    />,
  );
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ alerts: [{ labels: { alertname: 'X' } }] }) },
  });
  fireEvent.click(screen.getByRole('button', { name: '测试发送' }));
  fireEvent.click(await screen.findByRole('button', { name: '确认' }));
  expect(await screen.findByText(/没有产生投递结果/)).toBeInTheDocument();
});

it('opens the structured editor, loads capabilities and saves a draft definition', async () => {
  const definition = sampleDefinition();
  let putBody: {
    name?: string;
    enabled?: boolean;
    priority?: number;
    draft?: AlertBindingDefinition;
  } | null = null;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: ['alert_detail_dark_v2.html.j2'],
        field_types: ['text', 'timestamp', 'json', 'rich_text', 'uuid'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.put('/api/v1/alert-bindings/default', async ({ request }) => {
      putBody = (await request.json()) as typeof putBody;
      return HttpResponse.json(bindingRow({ name: putBody?.name }));
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  await user.click(screen.getByRole('button', { name: '编辑' }));
  const nameInput = await screen.findByLabelText('名称');
  expect(nameInput).toHaveValue('生产告警工单');
  await user.clear(nameInput);
  await user.type(nameInput, '新名称');
  await user.click(screen.getByRole('button', { name: '保存草稿' }));

  await waitFor(() => expect(putBody).not.toBeNull());
  const body = putBody as unknown as {
    name: string;
    enabled: boolean;
    priority: number;
    draft: AlertBindingDefinition;
  };
  expect(body.name).toBe('新名称');
  expect(body.enabled).toBe(true);
  expect(body.priority).toBe(10);
  expect(body.draft.match?.receiver).toBe('yida-cgzair');
  expect(body.draft.target).toMatchObject({ app: 'cgzair_prod', form_uuid: 'FORM-XXXX' });
  expect(body.draft.fields?.[0]).toMatchObject({
    field: 'textField_Title',
    label: '告警标题',
    type: 'text',
    path: 'annotations.title',
  });
  expect(body.draft.events?.fired?.action).toBe('start_instance');
  expect(body.draft.display?.federation_kind).toBe('external_alert');
  expect(body.draft.display?.columns?.[0]).toMatchObject({
    field: 'textField_Title',
    label_zh: '告警标题',
    position: 0,
  });
  expect(body.draft.display?.columns?.[0].column_key).toMatch(/^alert_default_textfield_title[0-9a-f]{8}$/);
});


it('round-trips a definition through the editor without mutating values, events or display positions', async () => {
  const definition: AlertBindingDefinition = {
    match: {
      receiver: 'yida-cgzair',
      labels: [
        { path: 'labels.environment', op: 'eq', value: 'prod' },
        { path: 'labels.severity', op: 'in', values: ['critical', 'important'] },
        { path: 'labels.silenced', op: 'exists', value: false },
      ],
    },
    target: {
      app: 'cgzair_prod',
      form_uuid: 'FORM-XXXX',
      message_template: 'alert_detail_dark_v2.html.j2',
    },
    fields: [
      {
        field: 'textField_mdpewke8',
        label: '告警标题',
        label_en: 'Alert title',
        type: 'text',
        path: 'annotations.title',
        default: 'No Summary Provided',
      },
      {
        field: 'editorField_mdpp3tkz',
        label: '告警详情',
        type: 'rich_text',
        path: 'annotations.details',
        template: 'alert_detail_dark_v2.html.j2',
      },
      {
        field: 'textField_mif6gq7d',
        label: '告警加工信息',
        type: 'text',
        value_template: '{{ alert | labels_annotations_kv }}',
      },
      { field: 'textField_minalc1d', label: '告警原始信息', type: 'json', path: '.' },
      {
        field: 'textField_mdsz679g',
        label: '告警唯一标识',
        type: 'uuid',
        path: ['fingerprint', 'startsAt'],
      },
      { field: 'dateField_mdqphoxb', label: '告警发生时间', type: 'timestamp', path: 'startsAt' },
      {
        field: 'dateField_mds5icrp',
        label: 'SLA-响应时间',
        type: 'timestamp',
        action: 'offset_now',
        path: 'labels.cmdb_service_sla_response_time',
      },
      { field: 'datefield_M0uM0mLt', label: '推送时间', type: 'timestamp', action: 'now' },
      {
        field: 'employeeField_mdpewkea',
        label: '告警响应工程师',
        type: 'employee',
        path: 'labels.cmdb_product_ops_owner_userid',
        default: '',
      },
      { field: 'numberField_priority', label: '优先级', type: 'number', value: 0, default: 42 },
      { field: 'textField_flag', label: '标记', type: 'text', value: true, default: false },
    ],
    events: {
      fired: {
        action: 'start_instance',
        fields: ['selectField_mdqphoxc', 'dateField_mdwj476m'],
      },
      resolved: {
        action: 'update_instance',
        fields: ['selectField_mdqphoxc', 'dateField_mdwj476m', 'datefield_iUyyYGbg'],
      },
    },
    display: {
      federation_kind: 'external_alert',
      path_prefix: '',
      columns: [
        {
          column_key: 'alert_title',
          field: 'textField_mdpewke8',
          label_zh: '告警标题',
          label_en: 'Alert title',
          render: 'text',
          position: 10,
        },
        {
          column_key: 'alert_priority',
          field: 'numberField_priority',
          label_zh: '优先级',
          label_en: 'Priority',
          render: 'badge',
          position: 3,
        },
      ],
    },
  };
  let putBody: { draft?: AlertBindingDefinition } | null = null;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: ['alert_detail_dark_v2.html.j2'],
        field_types: ['text', 'employee', 'number', 'timestamp', 'json', 'rich_text', 'uuid'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.put('/api/v1/alert-bindings/default', async ({ request }) => {
      putBody = (await request.json()) as typeof putBody;
      return HttpResponse.json(bindingRow());
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  await user.click(screen.getByRole('button', { name: '编辑' }));
  await screen.findByLabelText('名称');
  await user.click(screen.getByRole('button', { name: '保存草稿' }));

  await waitFor(() => expect(putBody).not.toBeNull());
  const body = putBody as unknown as { draft?: AlertBindingDefinition };
  expect(body.draft).toEqual(definition);
});

it('disables sync with a hint when display.columns is empty without column API calls', async () => {
  const definition: AlertBindingDefinition = {
    ...sampleDefinition(),
    display: { federation_kind: 'external_alert', path_prefix: '', columns: [] },
  };
  let detailCalls = 0;
  let columnCalls = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () => {
      detailCalls += 1;
      return HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] });
    }),
    http.get('/api/v1/federation/columns', () => {
      columnCalls += 1;
      return HttpResponse.json({ items: [], total: 0 });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');

  const syncButton = screen.getByRole('button', { name: '从告警映射同步展示列' });
  await waitFor(() => expect(syncButton).toBeDisabled());
  expect(screen.getByText(/display\.columns 为空/)).toBeInTheDocument();
  expect(detailCalls).toBe(1);

  await user.click(syncButton);
  expect(detailCalls).toBe(1);
  expect(columnCalls).toBe(0);
});

it('updates instead of recreating after create succeeds and publish fails', async () => {
  const existing = bindingRow({ key: 'existing', name: '已有映射', active_version: 0 });
  let createCalls = 0;
  let putCalls = 0;
  let publishCalls = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [existing], total: 1 })),
    http.get('/api/v1/alert-bindings/existing', () =>
      HttpResponse.json({ ...existing, draft: {}, definition: null, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text', 'timestamp'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.post('/api/v1/alert-bindings', async ({ request }) => {
      createCalls += 1;
      const body = (await request.json()) as { key: string; name: string };
      return HttpResponse.json(
        bindingRow({ key: body.key, name: body.name, active_version: 0 }),
        { status: 201 },
      );
    }),
    http.post('/api/v1/alert-bindings/new-binding/publish', () => {
      publishCalls += 1;
      if (publishCalls === 1) {
        return HttpResponse.json(
          { error: 'invalid alert binding definition: target.app is required' },
          { status: 400 },
        );
      }
      return HttpResponse.json({ key: 'new-binding', version: 1 });
    }),
    http.put('/api/v1/alert-bindings/new-binding', async ({ request }) => {
      putCalls += 1;
      const body = (await request.json()) as { name?: string };
      return HttpResponse.json(
        bindingRow({ key: 'new-binding', name: body.name ?? '新映射', active_version: 1 }),
      );
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('已有映射');

  await user.click(screen.getByRole('button', { name: '新建' }));
  const dialog = await screen.findByRole('dialog');
  await user.type(within(dialog).getByLabelText('Key'), 'new-binding');
  await user.type(within(dialog).getByLabelText('名称'), '新映射');

  await user.click(within(dialog).getByRole('button', { name: '发布' }));
  await waitFor(() => expect(publishCalls).toBe(1));
  expect(createCalls).toBe(1);
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('target.app is required');

  // The first create already succeeded, so retrying publish must PUT the
  // created key instead of POSTing createAlertBinding again.
  await user.click(within(dialog).getByRole('button', { name: '发布' }));
  await waitFor(() => expect(publishCalls).toBe(2));
  expect(createCalls).toBe(1);
  expect(putCalls).toBe(1);
});

it('sends PUT not POST when saving a draft after create succeeded and publish failed', async () => {
  const existing = bindingRow({ key: 'existing', name: '已有映射', active_version: 0 });
  let createCalls = 0;
  let putCalls = 0;

  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [existing], total: 1 })),
    http.get('/api/v1/alert-bindings/existing', () =>
      HttpResponse.json({ ...existing, draft: {}, definition: null, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({ apps: [], templates: [], field_types: ['text'], timestamp_actions: ['now'] }),
    ),
    http.post('/api/v1/alert-bindings', async ({ request }) => {
      createCalls += 1;
      const body = (await request.json()) as { key: string; name: string };
      return HttpResponse.json(
        bindingRow({ key: body.key, name: body.name, active_version: 0 }),
        { status: 201 },
      );
    }),
    http.post('/api/v1/alert-bindings/new-binding/publish', () =>
      HttpResponse.json({ error: 'validation failed' }, { status: 400 }),
    ),
    http.put('/api/v1/alert-bindings/new-binding', async ({ request }) => {
      putCalls += 1;
      const body = (await request.json()) as { name?: string };
      return HttpResponse.json(
        bindingRow({ key: 'new-binding', name: body.name ?? '新映射', active_version: 0 }),
      );
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('已有映射');

  await user.click(screen.getByRole('button', { name: '新建' }));
  const dialog = await screen.findByRole('dialog');
  await user.type(within(dialog).getByLabelText('Key'), 'new-binding');
  await user.type(within(dialog).getByLabelText('名称'), '新映射');

  await user.click(within(dialog).getByRole('button', { name: '发布' }));
  await waitFor(() => expect(createCalls).toBe(1));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('validation failed');

  await user.click(within(dialog).getByRole('button', { name: '保存草稿' }));
  await waitFor(() => expect(putCalls).toBe(1));
  expect(createCalls).toBe(1);
});

it('loads Yida form fields and derives alert paths from the preview sample', async () => {
  const definition = sampleDefinition();
  let formFieldsCalls = 0;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: ['alert_detail_dark_v2.html.j2'],
        field_types: ['text', 'timestamp', 'json', 'rich_text', 'uuid'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.get('/api/v1/alert-bindings/forms/:formUuid/fields', () => {
      formFieldsCalls += 1;
      return HttpResponse.json({
        form_uuid: 'FORM-XXXX',
        fields: [
          { field: 'textField_new', label: '新增标题', type: 'text' },
          { field: 'dateField_new', label: '新增时间', type: 'timestamp' },
        ],
      });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));

  await waitFor(() => expect(formFieldsCalls).toBeGreaterThan(0));
  expect(await screen.findByText('已加载 2 个表单字段')).toBeInTheDocument();

  const payload = JSON.stringify({
    alerts: [
      {
        status: 'firing',
        labels: { alertname: 'HighCPU', severity: 'critical' },
        annotations: { title: 'CPU high' },
      },
    ],
  });
  const textarea = screen.getByLabelText('Alertmanager 载荷 JSON');
  fireEvent.change(textarea, { target: { value: payload } });

  await waitFor(() => {
    const paths = Array.from(document.querySelectorAll('#ab-alert-paths option')).map(
      (option) => (option as HTMLOptionElement).value,
    );
    expect(paths).toContain('labels.severity');
    expect(paths).toContain('annotations.title');
  });
  const formFieldOptions = Array.from(document.querySelectorAll('#ab-yida-form-fields option')).map(
    (option) => (option as HTMLOptionElement).value,
  );
  expect(formFieldOptions).toContain('textField_new');
});

it('selects alert sources and Yida targets, adds unmapped fields, chooses event fields and saves', async () => {
  const definition: AlertBindingDefinition = {
    match: { receiver: 'yida-cgzair', labels: [] },
    target: { app: 'cgzair_prod', form_uuid: 'FORM-XXXX' },
    fields: [],
    events: { fired: { action: 'start_instance' }, resolved: { action: 'update_instance' } },
    display: { federation_kind: 'external_alert', path_prefix: '', columns: [] },
  };
  let putBody: { draft?: AlertBindingDefinition } | null = null;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text', 'timestamp', 'employee'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.get('/api/v1/alert-bindings/forms/:formUuid/fields', () =>
      HttpResponse.json({
        form_uuid: 'FORM-XXXX',
        fields: [
          { field: 'textField_title', label: '告警标题', type: 'text' },
          { field: 'dateField_time', label: '告警时间', type: 'timestamp' },
          { field: 'employeeField_owner', label: '负责人', type: 'employee' },
        ],
      }),
    ),
    http.put('/api/v1/alert-bindings/default', async ({ request }) => {
      putBody = (await request.json()) as typeof putBody;
      return HttpResponse.json(bindingRow());
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  expect(await screen.findByText('已加载 3 个表单字段')).toBeInTheDocument();

  // Standard alert fields are selectable before a sample payload exists.
  expect(screen.getByRole('button', { name: '使用告警字段 status' })).toBeInTheDocument();

  const samplePayload = JSON.stringify({
    receiver: 'yida-cgzair',
    alerts: [
      {
        status: 'firing',
        labels: { severity: 'critical', alertname: 'HighCPU' },
        annotations: { title: 'CPU high' },
      },
    ],
  });
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: samplePayload },
  });

  const titleFieldButton = await screen.findByRole('button', { name: '使用告警字段 annotations.title' });
  expect(titleFieldButton).toHaveTextContent('CPU high');
  await user.click(titleFieldButton);

  const row1 = await screen.findByRole('group', { name: '字段映射 1' });
  expect(within(row1).getByRole('combobox', { name: '选择告警字段路径 1' })).toHaveTextContent(
    'annotations.title',
  );
  expect(within(row1).getByText('示例：CPU high')).toBeInTheDocument();

  await selectOption(
    within(row1).getByRole('combobox', { name: '选择告警字段路径 1' }),
    'labels.severity',
  );
  expect(await within(row1).findByText('示例：critical')).toBeInTheDocument();

  await selectOption(
    within(row1).getByRole('combobox', { name: '选择宜搭字段 1' }),
    '告警标题 (textField_title)',
  );

  // Unmapped Yida fields are listed and can be added with one click.
  expect(screen.getByText('未映射的宜搭字段 (2)')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '展开' }));
  await user.click(screen.getByRole('button', { name: '添加未映射字段 dateField_time' }));

  const row2 = await screen.findByRole('group', { name: '字段映射 2' });
  expect(within(row2).getByRole('combobox', { name: '选择宜搭字段 2' })).toHaveTextContent(
    '告警时间 (dateField_time)',
  );

  // Source kind is selectable per row; choosing Now clears the alert field.
  await selectOption(within(row2).getByRole('combobox', { name: '来源类型 2' }), '当前时间');
  expect(within(row2).getByText('写入当前时间（毫秒时间戳）')).toBeInTheDocument();

  // Event fields are chosen from mapped target fields via checkboxes.
  await selectOption(screen.getByRole('combobox', { name: '触发事件字段范围' }), '仅指定字段');
  const dateEventCheckbox = await screen.findByRole('checkbox', {
    name: '触发事件字段 dateField_time',
  });
  expect(dateEventCheckbox).toBeChecked();
  await user.click(dateEventCheckbox);

  await user.click(screen.getByRole('button', { name: '保存草稿' }));
  await waitFor(() => expect(putBody).not.toBeNull());
  const draft = (putBody as unknown as { draft: AlertBindingDefinition }).draft;
  expect(draft.fields).toEqual([
    {
      field: 'textField_title',
      type: 'text',
      label: '告警标题',
      label_en: '告警标题',
      path: 'labels.severity',
    },
    {
      field: 'dateField_time',
      type: 'timestamp',
      label: '告警时间',
      label_en: '告警时间',
      action: 'now',
    },
  ]);
  expect(draft.events?.fired).toEqual({
    action: 'start_instance',
    fields: ['textField_title'],
  });
});

it('shows row-level preview values/errors and keeps advanced settings collapsed', async () => {
  const definition: AlertBindingDefinition = {
    match: { receiver: 'yida-cgzair', labels: [] },
    target: { app: 'cgzair_prod', form_uuid: 'FORM-XXXX' },
    fields: [
      { field: 'textField_title', label: '告警标题', type: 'text', path: 'annotations.title' },
      { field: 'dateField_time', label: '告警时间', type: 'timestamp', path: 'startsAt' },
    ],
    events: { fired: { action: 'start_instance' }, resolved: { action: 'update_instance' } },
    display: { federation_kind: 'external_alert', path_prefix: '', columns: [] },
  };
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text', 'timestamp'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.get('/api/v1/alert-bindings/forms/:formUuid/fields', () =>
      HttpResponse.json({
        form_uuid: 'FORM-XXXX',
        fields: [
          { field: 'textField_title', label: '告警标题', type: 'text' },
          { field: 'dateField_time', label: '告警时间', type: 'timestamp' },
        ],
      }),
    ),
    http.post('/api/v1/alert-bindings/preview', () =>
      HttpResponse.json({
        results: [
          {
            alert_index: 0,
            fingerprint: 'fp-1',
            matched: true,
            form_data_json: '{"textField_title":"CPU high"}',
            errors: [{ field: 'dateField_time', reason: 'required value missing' }],
          },
        ],
        warnings: [],
      }),
    ),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  expect(await screen.findByText('已加载 2 个表单字段')).toBeInTheDocument();

  const row1 = await screen.findByRole('group', { name: '字段映射 1' });
  expect(within(row1).queryByLabelText('中文标签 1')).not.toBeInTheDocument();
  await user.click(within(row1).getByRole('button', { name: '高级设置' }));
  expect(within(row1).getByLabelText('中文标签 1')).toHaveValue('告警标题');

  const samplePayload = JSON.stringify({
    alerts: [
      {
        status: 'firing',
        labels: { severity: 'critical' },
        annotations: { title: 'CPU high' },
        startsAt: '2026-01-01T00:00:00Z',
      },
    ],
  });
  fireEvent.change(screen.getByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: samplePayload },
  });
  await user.click(screen.getByRole('button', { name: '预览' }));

  expect(await screen.findByText(/预览值：.*CPU high/)).toBeInTheDocument();
  expect(await screen.findByText(/预览错误：required value missing/)).toBeInTheDocument();
});

it('auto-loads Yida form fields when a new binding form UUID loses focus', async () => {
  const existing = bindingRow({ key: 'existing', name: '已有映射', active_version: 0 });
  let fieldCalls = 0;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [existing], total: 1 })),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text'],
        timestamp_actions: [],
      }),
    ),
    http.get('/api/v1/alert-bindings/forms/:formUuid/fields', () => {
      fieldCalls += 1;
      return HttpResponse.json({
        form_uuid: 'FORM-NEW',
        fields: [{ field: 'textField_new', label: '新字段', type: 'text' }],
      });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('已有映射');
  await user.click(screen.getByRole('button', { name: '新建' }));
  const dialog = await screen.findByRole('dialog');
  const formUUIDInput = within(dialog).getByLabelText('表单 UUID');
  fireEvent.change(formUUIDInput, { target: { value: 'FORM-NEW' } });
  fireEvent.blur(formUUIDInput);

  await waitFor(() => expect(fieldCalls).toBe(1));
  expect(await within(dialog).findByText('已加载 1 个表单字段')).toBeInTheDocument();
});

it('fetches a live sample payload from a configured Prometheus or Alertmanager source', async () => {
  const definition = sampleDefinition();
  const fetchedPayload = {
    receiver: 'yida-cgzair',
    status: 'firing',
    alerts: [
      {
        status: 'firing',
        labels: { severity: 'critical', alertname: 'HighCPU' },
        annotations: { title: 'CPU high' },
        startsAt: '2026-12-22T08:00:00Z',
        endsAt: '0001-01-01T00:00:00Z',
        fingerprint: 'abc123',
      },
    ],
  };
  const alertmanagerPayload = {
    receiver: 'yida-cgzair',
    status: 'firing',
    alerts: [
      {
        status: 'firing',
        labels: { severity: 'warning', alertname: 'NodeDown' },
        annotations: { title: 'Node down' },
        startsAt: '2026-12-22T09:00:00Z',
        endsAt: '0001-01-01T00:00:00Z',
        fingerprint: 'def456',
      },
    ],
  };
  let sampleBody: unknown = null;
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: ['alert_detail_dark_v2.html.j2'],
        field_types: ['text', 'timestamp', 'json', 'rich_text', 'uuid'],
        timestamp_actions: ['now', 'offset_now'],
      }),
    ),
    http.get('/api/v1/alert-bindings/sample-sources', () =>
      HttpResponse.json({
        items: [
          { kind: 'prometheus', id: 'prometheus', name: '平台 Prometheus', connection_id: 0 },
          { kind: 'prometheus', id: 'prometheus:7', name: '外部 Prometheus', connection_id: 7 },
          { kind: 'alertmanager', id: 'alertmanager', name: 'Alertmanager' },
          { kind: 'latest_alert', id: 'latest_alert', name: '最新告警' },
        ],
        total: 4,
      }),
    ),
    http.post('/api/v1/alert-bindings/sample-payload', async ({ request }) => {
      sampleBody = await request.json();
      const body = sampleBody as { source: string };
      if (body.source === 'latest_alert') {
        return HttpResponse.json({
          source: { kind: 'latest_alert', id: 'latest_alert', name: '最新告警' },
          fetched_at: '2026-12-22T09:30:00Z',
          alert_count: 1,
          total_alert_count: 1,
          truncated: 0,
          payload: alertmanagerPayload,
        });
      }
      if (body.source === 'alertmanager') {
        return HttpResponse.json({
          source: { kind: 'alertmanager', id: 'alertmanager', name: 'Alertmanager' },
          fetched_at: '2026-12-22T09:00:00Z',
          alert_count: 1,
          total_alert_count: 1,
          truncated: 0,
          payload: alertmanagerPayload,
        });
      }
      return HttpResponse.json({
        source: { kind: 'prometheus', id: 'prometheus:7', name: '外部 Prometheus', connection_id: 7 },
        fetched_at: '2026-12-22T08:00:00Z',
        alert_count: 1,
        total_alert_count: 1,
        truncated: 0,
        payload: fetchedPayload,
      });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));

  const sourceSelect = await screen.findByRole('combobox', { name: '实时告警来源' });
  await selectOption(sourceSelect, '外部 Prometheus · Prometheus');
  await user.click(screen.getByRole('button', { name: '获取告警' }));

  expect(await screen.findByText('已从 外部 Prometheus 获取 1 条活动告警')).toBeInTheDocument();
  expect(sampleBody).toEqual({
    source: 'prometheus',
    connection_id: 7,
    receiver: 'yida-cgzair',
  });
  const textarea = screen.getByLabelText('Alertmanager 载荷 JSON') as HTMLTextAreaElement;
  expect(JSON.parse(textarea.value)).toEqual(fetchedPayload);
  const severityFieldButton = await screen.findByRole('button', { name: '使用告警字段 labels.severity' });
  expect(severityFieldButton).toHaveTextContent('critical');

  await selectOption(sourceSelect, 'Alertmanager · Alertmanager');
  await user.click(screen.getByRole('button', { name: '获取告警' }));
  expect(await screen.findByText('已从 Alertmanager 获取 1 条活动告警')).toBeInTheDocument();
  expect(sampleBody).toEqual({
    source: 'alertmanager',
    connection_id: 0,
    receiver: 'yida-cgzair',
  });
  expect(JSON.parse(textarea.value)).toEqual(alertmanagerPayload);
  expect(await screen.findByRole('button', { name: '使用告警字段 labels.alertname' })).toHaveTextContent(
    'NodeDown',
  );

  await selectOption(sourceSelect, '最新告警 · Morse');
  await user.click(screen.getByRole('button', { name: '获取告警' }));
  expect(await screen.findByText('已从 最新告警 获取 1 条最新告警')).toBeInTheDocument();
  expect(sampleBody).toEqual({
    source: 'latest_alert',
    connection_id: 0,
    receiver: 'yida-cgzair',
  });
  expect(JSON.parse(textarea.value)).toEqual(alertmanagerPayload);
});

it('requires confirmation and sends a marked test alert from the mapping editor', async () => {
  const definition = sampleDefinition();
  let testBody: unknown = null;
  const alertmanagerPayload = {
    receiver: 'yida-cgzair',
    status: 'firing',
    alerts: [
      {
        status: 'firing',
        labels: { alertname: 'NodeDown' },
        annotations: { title: 'Node down' },
        fingerprint: 'def456',
      },
    ],
  };
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text'],
        timestamp_actions: [],
      }),
    ),
    http.post('/api/v1/alert-bindings/default/test-send', async ({ request }) => {
      testBody = await request.json();
      return HttpResponse.json({
        binding_key: 'default',
        binding_version: 2,
        results: [
          {
            alert_id: 'alert-test-1',
            form_instance_id: 'inst-test-1',
            notify_status: 'success',
            binding_key: 'default',
            binding_version: 2,
          },
        ],
      });
    }),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  const textarea = await screen.findByLabelText('Alertmanager 载荷 JSON');
  fireEvent.change(textarea, { target: { value: JSON.stringify(alertmanagerPayload) } });

  const sendButton = await screen.findByRole('button', { name: '测试发送' });
  expect(sendButton).toBeEnabled();
  await user.click(sendButton);
  expect(await screen.findByText(/真实发送.*条告警到宜搭/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '取消' }));
  expect(testBody).toBeNull();

  await user.click(screen.getByRole('button', { name: '测试发送' }));
  await user.click(await screen.findByRole('button', { name: '确认' }));
  expect(await screen.findByText(/inst-test-1/)).toBeInTheDocument();
  expect(testBody).toEqual({ payload: alertmanagerPayload });
});

it('disables test send until the binding is published and reports empty results', async () => {
  const definition = sampleDefinition();
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow({ active_version: 0 })], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow({ active_version: 0 }), draft: definition, definition: null, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({ apps: ['cgzair_prod'], templates: [], field_types: ['text'], timestamp_actions: [] }),
    ),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  expect(await screen.findByRole('button', { name: '测试发送' })).toBeDisabled();
  expect(await screen.findByText('请先发布绑定后再测试发送')).toBeInTheDocument();
});

it('shows a readable error when test send fails', async () => {
  const definition = sampleDefinition();
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({ apps: ['cgzair_prod'], templates: [], field_types: ['text'], timestamp_actions: [] }),
    ),
    http.post('/api/v1/alert-bindings/default/test-send', () =>
      HttpResponse.json({ error: 'yida unavailable' }, { status: 502 }),
    ),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  fireEvent.change(await screen.findByLabelText('Alertmanager 载荷 JSON'), {
    target: { value: JSON.stringify({ alerts: [{ labels: {} }] }) },
  });
  await user.click(await screen.findByRole('button', { name: '测试发送' }));
  await user.click(await screen.findByRole('button', { name: '确认' }));
  expect(await screen.findByText('测试发送失败：yida unavailable')).toBeInTheDocument();
});

it('shows a readable error when sample alert source fetching fails', async () => {
  const definition = sampleDefinition();
  server.use(
    http.get('/api/v1/alert-bindings', () => HttpResponse.json({ items: [bindingRow()], total: 1 })),
    http.get('/api/v1/alert-bindings/default', () =>
      HttpResponse.json({ ...bindingRow(), draft: definition, definition, versions: [] }),
    ),
    http.get('/api/v1/alert-bindings/capabilities', () =>
      HttpResponse.json({
        apps: ['cgzair_prod'],
        templates: [],
        field_types: ['text'],
        timestamp_actions: [],
      }),
    ),
    http.get('/api/v1/alert-bindings/sample-sources', () =>
      HttpResponse.json({
        items: [{ kind: 'prometheus', id: 'prometheus', name: '平台 Prometheus', connection_id: 0 }],
        total: 1,
      }),
    ),
    http.post('/api/v1/alert-bindings/sample-payload', () =>
      HttpResponse.json(
        { error: 'platform prometheus is disabled', code: 'sample_source_not_configured' },
        { status: 409 },
      ),
    ),
  );

  const user = userEvent.setup();
  render(<AlertBindingsCard />);
  await screen.findByText('生产告警工单');
  await user.click(screen.getByRole('button', { name: '编辑' }));
  await screen.findByRole('combobox', { name: '实时告警来源' });
  await user.click(screen.getByRole('button', { name: '获取告警' }));

  expect(
    await screen.findByText('该告警来源未配置或不可用，请检查连接配置'),
  ).toBeInTheDocument();
});
