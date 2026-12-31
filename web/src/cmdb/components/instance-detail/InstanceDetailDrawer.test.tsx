import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { server } from '@/test/msw-server';
import { useAuth } from '@/store/auth';

import type { CIType, TypeAttribute } from '../../api/citype';
import { ToastProvider } from '../Toast';
import { InstanceDetailDrawer } from './InstanceDetailDrawer';

// THE GRAPH ITSELF IS COVERED BY InstanceTopology.test.tsx. Here the canvas is
// a set of switches, so the test is about what the drawer does with a reported
// target: switch the subject, keep the topology tab, and follow that subject's
// own model metadata.
vi.mock('./InstanceTopology', () => ({
  InstanceTopology: ({
    instanceLabel,
    onNavigate,
  }: {
    instanceLabel: string;
    onNavigate?: (target: { ciID: number; typeID: number }) => void;
  }) => (
    <div data-testid="instance-topology">
      <span>{instanceLabel}</span>
      <button type="button" onClick={() => onNavigate?.({ ciID: 6, typeID: 1 })}>
        打开同模型资源
      </button>
      <button type="button" onClick={() => onNavigate?.({ ciID: 7, typeID: 2 })}>
        打开其他模型资源
      </button>
      <button type="button" onClick={() => onNavigate?.({ ciID: 5, typeID: 1 })}>
        打开当前资源
      </button>
    </div>
  ),
}));

vi.mock('./CIMonitoringTab', () => ({
  CIMonitoringTab: ({ ciID, provider }: { ciID: number; provider: string }) => (
    <div data-testid={`ci-monitoring-${provider}`}>
      {provider} {ciID}
    </div>
  ),
}));

const attribute = (id: number, name: string, alias: string, extra: Partial<TypeAttribute> = {}): TypeAttribute =>
  ({
    id,
    name,
    alias,
    value_type: '2',
    is_choice: false,
    is_list: false,
    is_password: false,
    is_reference: false,
    is_computed: false,
    is_required: false,
    order: id,
    default_show: true,
    inherited: false,
    ...extra,
  }) as TypeAttribute;

const host: CIType = {
  id: 1,
  name: 'host',
  alias: '主机',
  enabled: true,
  is_attached: true,
  order: 0,
  unique_key: 'hostname',
  parent_ids: [],
};

const switchModel: CIType = { ...host, id: 2, name: 'switch', alias: '交换机' };

const hostAttributes = [
  attribute(10, 'hostname', '主机标识'),
  attribute(11, 'note', '备注'),
  attribute(12, 'environment', '环境', {
    is_choice: true,
    choice_value: [
      { value: 'prod', option: { label: '生产' } },
      { value: 'test', option: { label: '测试' } },
    ],
  }),
  attribute(13, 'secret', '密钥', { is_password: true }),
  attribute(14, 'serial', '序列号', { is_computed: true }),
  attribute(15, 'metadata', '元数据', { value_type: '6' }),
  attribute(16, 'data_status', '状态', {
    is_choice: true,
    choice_value: [{ value: 'active', option: { label: '使用中' } }],
  }),
];
const switchAttributes = [attribute(20, 'hostname', '设备名'), attribute(21, 'role', '角色')];

let instanceReads: number[] = [];
let writes: Array<{ id: number; body: unknown }> = [];
let failWrite: string | null = null;
let instanceValues: Record<number, Record<string, unknown>> = {};
let instanceMeta: Record<number, { updated_at?: string; updated_by?: string }> = {};

const INSTANCE_TYPES: Record<number, number> = { 5: 1, 6: 1, 7: 2 };

function mocks() {
  instanceReads = [];
  writes = [];
  failWrite = null;
  instanceValues = {
    5: {
      hostname: 'web-01',
      note: 'rack A',
      environment: 'test',
      serial: 'SN-5',
      metadata: { region: 'cn' },
      data_status: 'active',
    },
    6: { hostname: 'web-02', note: '' },
    7: { hostname: 'sw-01', role: 'core' },
  };
  instanceMeta = {
    5: { updated_at: '2026-06-01T11:01:04Z', updated_by: 'admin' },
  };
  server.use(
    http.get('/api/v1/cmdb/instances/:id', ({ params }) => {
      const id = Number(params.id);
      instanceReads.push(id);
      return HttpResponse.json({
        ci_id: id,
        type_id: INSTANCE_TYPES[id] ?? 1,
        ...instanceMeta[id],
        values: instanceValues[id] ?? {},
      });
    }),
    http.put('/api/v1/cmdb/instances/:id', async ({ request, params }) => {
      const id = Number(params.id);
      // The write body is flat: attribute names sit at the top level.
      const body = (await request.json()) as Record<string, unknown>;
      writes.push({ id, body });
      if (failWrite) {
        return HttpResponse.json({ message: failWrite }, { status: 400 });
      }
      instanceValues[id] = { ...(instanceValues[id] ?? {}), ...body };
      return HttpResponse.json({ ci_id: id, created: false });
    }),
    http.get('/api/v1/cmdb/ci-types/switch/attributes', () =>
      HttpResponse.json({ type_id: 2, unique_id: 20, unique: 'hostname', attributes: switchAttributes }),
    ),
    http.get('/api/v1/cmdb/ci-types/switch/attribute-groups', () => HttpResponse.json([])),
    http.get('/api/v1/cmdb/ci-types/:model/relation-parents', () => HttpResponse.json({ items: [], total: 0 })),
    http.get('/api/v1/cmdb/ci-types/:model/relation-children', () => HttpResponse.json({ items: [], total: 0 })),
    http.get('/api/v1/cmdb/ci-relations/search', () =>
      HttpResponse.json({ numfound: 0, total: 0, page: 1, result: [] }),
    ),
    http.get('/api/v1/cmdb/history/ci/:id', () =>
      HttpResponse.json({
        items: [
          {
            id: 1,
            record_id: 11,
            uid: 7,
            operate_type: '2',
            ci_id: 5,
            attr_id: 11,
            attr_name: 'note',
            attr_alias: '备注',
            old: 'a',
            new: 'b',
            created_at: '2026-10-01T10:00:00Z',
          },
        ],
        total: 1,
        page: 1,
        page_size: 20,
      }),
    ),
  );
}

function renderDrawer(
  onEdit = vi.fn(),
  initialTab: 'overview' | 'topology' | 'history' = 'topology',
  onInstanceSaved = vi.fn(),
) {
  render(
    <ToastProvider>
      <InstanceDetailDrawer
        model={host}
        models={[host, switchModel]}
        attributes={hostAttributes}
        groups={[]}
        instanceID={5}
        initialTab={initialTab}
        onClose={() => undefined}
        onEdit={onEdit}
        onInstanceSaved={onInstanceSaved}
      />
    </ToastProvider>,
  );
  return { onEdit, onInstanceSaved };
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAuth.setState({ token: null, role: 'admin' });
});

afterEach(() => {
  useAuth.setState({ token: null, role: null });
});

describe('switching resources from the topology', () => {
  it('re-roots the drawer on a same-model node and keeps editing that model', async () => {
    const user = userEvent.setup();
    mocks();
    const { onEdit } = renderDrawer();

    const drawer = await screen.findByRole('dialog');
    const topology = await within(drawer).findByTestId('instance-topology');
    await waitFor(() => expect(topology).toHaveTextContent('web-01'));

    await user.click(within(drawer).getByRole('button', { name: '打开同模型资源' }));

    await waitFor(() => expect(within(drawer).getAllByText('web-02').length).toBeGreaterThan(0));
    expect(within(drawer).getByText('ID: 6')).toBeInTheDocument();
    // The topology tab stays active, the way cantor kept its topology tab.
    expect(within(drawer).getByRole('tab', { name: '拓扑' })).toHaveAttribute('aria-selected', 'true');

    await user.click(within(drawer).getByRole('button', { name: '编辑' }));
    expect(onEdit).toHaveBeenCalledWith(6);
    // Same model: the metadata already on screen is reused, not refetched.
    expect(instanceReads).toEqual([5, 6]);
  });

  it('labels the topology root with the model display attribute rather than its identifier', async () => {
    mocks();
    const uuid = '896fcdc1-c02b-5681-96af-5f4640';
    instanceValues[5] = { uuid, name: '零售产品线' };
    const productLine: CIType = {
      ...host,
      name: 'product_line',
      alias: '产品线',
      unique_key: 'uuid',
      show_name: 'name',
    };
    render(
      <ToastProvider>
        <InstanceDetailDrawer
          model={productLine}
          models={[productLine]}
          attributes={[attribute(30, 'uuid', 'UUID'), attribute(31, 'name', '名称')]}
          groups={[]}
          instanceID={5}
          initialTab="topology"
          onClose={() => undefined}
          onEdit={() => undefined}
          onInstanceSaved={() => undefined}
        />
      </ToastProvider>,
    );

    const drawer = await screen.findByRole('dialog');
    const topology = await within(drawer).findByTestId('instance-topology');
    await waitFor(() => expect(topology).toHaveTextContent('零售产品线'));
    expect(topology).not.toHaveTextContent(uuid);
  });

  it('resolves a cross-model node with its own model metadata', async () => {
    const user = userEvent.setup();
    mocks();
    const { onEdit } = renderDrawer();

    const drawer = await screen.findByRole('dialog');
    await waitFor(() =>
      expect(within(drawer).getByTestId('instance-topology')).toHaveTextContent('web-01'),
    );

    await user.click(within(drawer).getByRole('button', { name: '打开其他模型资源' }));

    await waitFor(() => expect(within(drawer).getAllByText('sw-01').length).toBeGreaterThan(0));
    expect(within(drawer).getByText('ID: 7')).toBeInTheDocument();
    // The page's edit form belongs to the page's model, so a cross-model jump
    // is read-only rather than opening the wrong form.
    expect(within(drawer).queryByRole('button', { name: '编辑' })).not.toBeInTheDocument();
    expect(onEdit).not.toHaveBeenCalled();

    await user.click(within(drawer).getByRole('tab', { name: '详情' }));
    expect(await within(drawer).findByText('设备名')).toBeInTheDocument();
    expect(within(drawer).getByText('core')).toBeInTheDocument();
    // The previous model's labels must not leak into the new subject.
    expect(within(drawer).queryByText('主机标识')).not.toBeInTheDocument();
  });

  it('ignores a double-click on the resource already shown', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer();

    const drawer = await screen.findByRole('dialog');
    await waitFor(() =>
      expect(within(drawer).getByTestId('instance-topology')).toHaveTextContent('web-01'),
    );

    await user.click(within(drawer).getByRole('button', { name: '打开当前资源' }));

    expect(within(drawer).getByTestId('instance-topology')).toHaveTextContent('web-01');
    expect(instanceReads).toEqual([5]);
  });
});

describe('the detail header', () => {
  it('shows the model, status and audit metadata around the name', async () => {
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    expect(await within(drawer).findByText('ID: 5')).toBeInTheDocument();
    // The model is a tag next to the name, not the page title.
    expect(within(drawer).getByText('主机')).toBeInTheDocument();
    // The status the user asked to add to this layout.
    expect(within(drawer).getAllByText('使用中').length).toBeGreaterThan(0);
    expect(within(drawer).getByText(/更新时间:/)).toBeInTheDocument();
    expect(within(drawer).getByText('更新人: admin')).toBeInTheDocument();
  });

  it('frames the attributes with the same header as related resources', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    const heading = await within(drawer).findByRole('heading', { name: '属性' });
    const header = heading.closest('header');
    expect(header).not.toBeNull();
    if (!header) return;
    // Count and refresh live in the header, mirroring 关联关系.
    expect(within(header).getByText(String(hostAttributes.length))).toBeInTheDocument();
    const before = instanceReads.length;
    await user.click(within(header).getByRole('button', { name: '刷新' }));
    await waitFor(() => expect(instanceReads.length).toBeGreaterThan(before));
  });
});

describe('the attribute list', () => {
  it('does not label inherited attributes with their parent model', async () => {
    mocks();
    render(
      <ToastProvider>
        <InstanceDetailDrawer
          model={host}
          models={[host, switchModel]}
          attributes={[
            ...hostAttributes,
            attribute(17, 'level', '等级', { inherited: true, inherited_from: '基础模型' }),
          ]}
          groups={[]}
          instanceID={5}
          initialTab="overview"
          onClose={() => undefined}
          onEdit={() => undefined}
          onInstanceSaved={() => undefined}
        />
      </ToastProvider>,
    );

    const drawer = await screen.findByRole('dialog');
    // The attribute is still listed; only the inheritance badge is gone.
    expect(await within(drawer).findByText('等级')).toBeInTheDocument();
    expect(within(drawer).queryByText(/继承自/)).toBeNull();
  });
});

describe('editing a value in the detail view', () => {
  it('writes only the changed attribute and updates the drawer header', async () => {
    const user = userEvent.setup();
    mocks();
    const { onInstanceSaved } = renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 主机标识' }));
    const input = within(drawer).getByRole('textbox', { name: '主机标识' });
    await user.clear(input);
    await user.type(input, 'web-09');
    // No Save button: Enter (or leaving the field) writes the value.
    await user.keyboard('{Enter}');

    await waitFor(() => expect(writes).toHaveLength(1));
    // A SINGLE-ATTRIBUTE WRITE: the other fields are not resent, so a stale
    // detail view cannot overwrite a change made elsewhere.
    expect(writes[0]).toEqual({ id: 5, body: { hostname: 'web-09' } });
    expect(await screen.findByText('已保存')).toBeInTheDocument();
    // The list behind the drawer refreshes through this callback.
    expect(onInstanceSaved).toHaveBeenCalledWith(5);
    // The header reads the same instance state, so the display name follows.
    expect(await within(drawer).findByRole('heading', { name: 'web-09' })).toBeInTheDocument();
  });

  it('edits a choice by its configured label', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 环境' }));
    await user.click(within(drawer).getByRole('combobox', { name: '环境' }));
    await user.click(await screen.findByRole('option', { name: '生产' }));

    // A choice writes on selection, not on a second confirmation.
    await waitFor(() => expect(writes).toHaveLength(1));
    // THE CODE IS THE WIRE VALUE; the label was only what the operator read.
    expect(writes[0]).toEqual({ id: 5, body: { environment: 'prod' } });
  });

  it('refuses malformed JSON before it reaches the API and sends valid JSON as an object', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 元数据' }));
    const area = within(drawer).getByRole('textbox', { name: '元数据' });
    fireEvent.change(area, { target: { value: 'not json' } });
    await user.tab();

    expect(within(drawer).getByRole('alert')).toHaveTextContent('JSON 格式无效');
    expect(writes).toHaveLength(0);

    await user.click(area);
    fireEvent.change(area, { target: { value: '{"b":2}' } });
    await user.tab();

    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]).toEqual({ id: 5, body: { metadata: { b: 2 } } });
  });

  it('keeps the editor open with the backend message when a save is refused', async () => {
    const user = userEvent.setup();
    mocks();
    failWrite = '备注 不合法';
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 备注' }));
    const input = within(drawer).getByRole('textbox', { name: '备注' });
    await user.clear(input);
    await user.type(input, 'bad');
    await user.keyboard('{Enter}');

    expect(await within(drawer).findByRole('alert')).toHaveTextContent('备注 不合法');
    // The draft survives: a refused save must not make the operator retype it.
    expect(within(drawer).getByRole('textbox', { name: '备注' })).toHaveValue('bad');
  });

  it('discards the draft on Escape and does not write', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 备注' }));
    const input = within(drawer).getByRole('textbox', { name: '备注' });
    await user.clear(input);
    await user.type(input, 'discard me');
    await user.keyboard('{Escape}');

    expect(within(drawer).queryByRole('textbox', { name: '备注' })).not.toBeInTheDocument();
    expect(writes).toHaveLength(0);
    // Escape cancels the row, not the whole drawer.
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(within(drawer).getByText('rack A')).toBeInTheDocument();
  });

  it('closes an untouched field without writing when focus leaves', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await user.click(await within(drawer).findByRole('button', { name: '编辑 备注' }));
    await user.tab();

    expect(writes).toHaveLength(0);
    expect(within(drawer).queryByRole('textbox', { name: '备注' })).not.toBeInTheDocument();
  });

  it('offers inline editing for secrets but not for computed attributes', async () => {
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await within(drawer).findByText('密钥');
    expect(within(drawer).getByRole('button', { name: '编辑 密钥' })).toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: '编辑 序列号' })).not.toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '编辑 主机标识' })).toBeInTheDocument();
  });
});

describe('the history tab rollback entry', () => {
  it('offers a writer the rollback entry', async () => {
    useAuth.setState({ token: null, role: 'user' });
    mocks();
    renderDrawer(vi.fn(), 'history');

    const drawer = await screen.findByRole('dialog');
    expect(await within(drawer).findByText('备注')).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '回滚' })).toBeInTheDocument();
    expect(
      within(drawer).getByRole('button', { name: '回滚到此变更之前' }),
    ).toBeInTheDocument();
  });

  it('keeps a read-only peek free of write entries', async () => {
    useAuth.setState({ token: null, role: 'user' });
    mocks();
    render(
      <ToastProvider>
        <InstanceDetailDrawer
          model={host}
          models={[host, switchModel]}
          attributes={hostAttributes}
          groups={[]}
          instanceID={5}
          initialTab="history"
          onClose={() => undefined}
        />
      </ToastProvider>,
    );

    const drawer = await screen.findByRole('dialog');
    await within(drawer).findByText('备注');
    expect(within(drawer).queryByRole('button', { name: '回滚' })).not.toBeInTheDocument();
    expect(
      within(drawer).queryByRole('button', { name: '回滚到此变更之前' }),
    ).not.toBeInTheDocument();
  });
});

describe('read-only peek', () => {
  it('hides every edit affordance when readOnly is set', async () => {
    mocks();
    render(
      <ToastProvider>
        <InstanceDetailDrawer
          model={host}
          models={[host, switchModel]}
          attributes={hostAttributes}
          groups={[]}
          instanceID={5}
          initialTab="overview"
          onClose={() => undefined}
          readOnly
        />
      </ToastProvider>,
    );

    const drawer = await screen.findByRole('dialog');
    await waitFor(() => expect(within(drawer).getAllByText('web-01').length).toBeGreaterThan(0));
    expect(within(drawer).queryByRole('button', { name: /^编辑/ })).not.toBeInTheDocument();
  });

  it('keeps inline editing when readOnly is omitted', async () => {
    mocks();
    renderDrawer(vi.fn(), 'overview');

    const drawer = await screen.findByRole('dialog');
    await waitFor(() => expect(within(drawer).getAllByText('web-01').length).toBeGreaterThan(0));
    expect(within(drawer).getAllByRole('button', { name: /^编辑/ }).length).toBeGreaterThan(0);
  });
});

describe('the header actions', () => {
  it('offers AI explain, knowledge, share and copy, without AI impact', async () => {
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    expect(within(drawer).getByRole('button', { name: 'AI 解读' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '知识库' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '分享' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '复制' })).toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: 'AI 影响面' })).not.toBeInTheDocument();
  });

  it('copies the resource deep link when sharing', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    fireEvent.click(within(drawer).getByRole('button', { name: '分享' }));

    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(expect.stringContaining('/cmdb/instances?type=host&ci=5')),
    );
    expect(await screen.findByText('链接已复制')).toBeInTheDocument();
  });

  it('copies a readable summary without duplicating the link', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    fireEvent.click(within(drawer).getByRole('button', { name: '复制' }));

    await waitFor(() => expect(writeText).toHaveBeenCalled());
    const copied = String(writeText.mock.calls[0]?.[0] ?? '');
    expect(copied).toContain('web-01');
    expect(copied).toContain('主机');
    expect(copied).toContain('ID');
    expect(copied).not.toContain('/cmdb/instances');
  });
});

describe('the top-level monitoring and alert tabs', () => {
  function mockFederationAndLinkage(linkage: { grafana: boolean; prometheus: boolean }) {
    server.use(
      http.get('/api/v1/observability/ci-types/1/linkage', () => HttpResponse.json(linkage)),
      http.get('/api/v1/federation/ci-types/1/mapping', () =>
        HttpResponse.json({ has_mapping: false }),
      ),
    );
  }

  it('shows Grafana monitoring and Prometheus alerts as separate tabs after topology', async () => {
    const user = userEvent.setup();
    mocks();
    mockFederationAndLinkage({ grafana: true, prometheus: true });
    renderDrawer();

    const drawer = await screen.findByRole('dialog');
    const monitoring = await within(drawer).findByRole('tab', { name: '监控' });
    const alerts = within(drawer).getByRole('tab', { name: '告警' });
    expect(within(drawer).getAllByRole('tab').slice(0, 4).map((t) => t.textContent?.trim())).toEqual([
      '详情',
      '拓扑',
      '监控',
      '告警',
    ]);
    expect(within(drawer).queryByRole('tab', { name: 'Grafana 仪表盘' })).not.toBeInTheDocument();
    expect(within(drawer).queryByRole('tab', { name: 'Prometheus 告警' })).not.toBeInTheDocument();

    await user.click(monitoring);
    expect(within(drawer).getByTestId('ci-monitoring-grafana')).toHaveTextContent('grafana 5');
    await user.click(alerts);
    expect(within(drawer).getByTestId('ci-monitoring-prometheus')).toHaveTextContent('prometheus 5');
  });

  it('shows only the Prometheus alert tab when Grafana is not configured', async () => {
    mocks();
    mockFederationAndLinkage({ grafana: false, prometheus: true });
    renderDrawer();

    const drawer = await screen.findByRole('dialog');
    expect(await within(drawer).findByRole('tab', { name: '告警' })).toBeInTheDocument();
    expect(within(drawer).queryByRole('tab', { name: '监控' })).not.toBeInTheDocument();
  });
});

describe('the attribute row actions', () => {
  it('shows AI explain, translate and copy beside the hover-revealed edit icon', async () => {
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    expect(await within(drawer).findByRole('button', { name: 'AI 解读 主机标识' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: 'AI 翻译 主机标识' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '复制 主机标识' })).toBeInTheDocument();
    expect(within(drawer).getByRole('button', { name: '编辑 主机标识' })).toBeInTheDocument();
  });

  it('reveals a password to an administrator and hides it again', async () => {
    const user = userEvent.setup();
    mocks();
    let reveals = 0;
    server.use(
      http.get('/api/v1/cmdb/instances/5/attributes/secret/password', () => {
        reveals += 1;
        return HttpResponse.json({ value: 's3cret' });
      }),
    );
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    expect(within(drawer).queryByText('s3cret')).not.toBeInTheDocument();
    await user.click(await within(drawer).findByRole('button', { name: '查看 密钥' }));
    expect(await within(drawer).findByText('s3cret')).toBeInTheDocument();
    expect(reveals).toBe(1);

    await user.click(within(drawer).getByRole('button', { name: '隐藏 密钥' }));
    expect(within(drawer).queryByText('s3cret')).not.toBeInTheDocument();
  });

  it('does not offer password reveal to a non-admin', async () => {
    useAuth.setState({ token: null, role: 'user' });
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    expect(await within(drawer).findByRole('button', { name: '编辑 密钥' })).toBeInTheDocument();
    expect(within(drawer).queryByRole('button', { name: '查看 密钥' })).not.toBeInTheDocument();
  });

  it('edits a password inline as a masked input without sending the old value', async () => {
    const user = userEvent.setup();
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    await user.click(await within(drawer).findByRole('button', { name: '编辑 密钥' }));
    const input = await within(drawer).findByLabelText('密钥');
    expect(input).toHaveAttribute('type', 'password');
    expect(input).toHaveValue('');

    await user.type(input, 'new-secret{Enter}');
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]).toMatchObject({ id: 5, body: { secret: 'new-secret' } });
    await waitFor(() => expect(within(drawer).queryByLabelText('密钥')).not.toBeInTheDocument());
  });

  it('copies the value the operator sees, not the stored code', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    mocks();
    renderDrawer(vi.fn(), 'overview');
    const drawer = await screen.findByRole('dialog');

    fireEvent.click(await within(drawer).findByRole('button', { name: '复制 环境' }));

    // `test` is the stored code; 测试 is what the row displays.
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('测试'));
  });
});
