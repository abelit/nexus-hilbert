import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';

import { server } from '@/test/msw-server';
import { useAuth } from '@/store/auth';
import RelationTypesPage from './RelationTypes';
import { ToastProvider } from '../components/Toast';

// The first CMDB page, against a mocked backend: the shared layer proven on a
// real endpoint rather than on a fixture.

function semantics(overrides: Record<string, unknown> = {}) {
  return {
    category: '',
    direction: '',
    propagates_default: false,
    weight_default: 0,
    inverse_of: '',
    transitive: false,
    sub_property_of: null,
    display_name_zh: '',
    display_name_en: '',
    description: '',
    deprecated: false,
    replacement: '',
    revision: 0,
    display_name_override: '',
    ...overrides,
  };
}

const rows = [
  {
    id: 1, name: 'depends_on', color: '#6366f1',
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z',
    ...semantics({
      category: 'dependency', direction: 'dst_to_src',
      propagates_default: true, weight_default: 0.8, display_name_zh: '依赖',
    }),
  },
  {
    id: 2, name: 'runs_on', color: '',
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z',
    ...semantics({
      category: 'runtime', direction: 'dst_to_src',
      propagates_default: true, weight_default: 1.0, display_name_zh: '运行于',
    }),
  },
  {
    id: 3, name: 'install', color: '#000000',
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z',
    ...semantics({
      category: 'runtime', direction: 'dst_to_src',
      propagates_default: true, weight_default: 0.8,
      deprecated: true, replacement: 'RUNS_ON',
    }),
  },
  {
    id: 4, name: 'CONTAINS', color: '#0ea5e9',
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-02T00:00:00Z',
    ...semantics({
      category: 'structure', direction: 'src_to_dst',
      inverse_of: 'PART_OF', transitive: true, display_name_zh: '包含',
    }),
  },
];

function renderPage() {
  return render(
    <ToastProvider>
      <RelationTypesPage />
    </ToastProvider>,
  );
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  // NO TOKEN ⇒ `useMe` makes no request, so `usePermissions` falls back to the
  // role the login response carried — which is what this sets.
  useAuth.setState({ token: null, role: 'admin' });
});

describe('the list', () => {
  it('draws what the endpoint returns', async () => {
    server.use(http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })));
    renderPage();

    expect(await screen.findByText('depends_on')).toBeInTheDocument();
    expect(screen.getByText('runs_on')).toBeInTheDocument();
    // A TYPE WITH NO COLOUR SHOWS A DASH rather than a transparent swatch that
    // looks like a rendering bug. The inverse column uses the same convention.
    expect(screen.getAllByText('—').length).toBeGreaterThan(0);
    // The semantic mirror is visible: category, direction and propagation.
    expect(screen.getByText('依赖')).toBeInTheDocument();
    expect(screen.getAllByText('目标→源').length).toBeGreaterThan(0);
    expect(screen.getAllByText('传播 · 0.8').length).toBeGreaterThan(0);
    expect(screen.getByText('已弃用')).toBeInTheDocument();
    expect(screen.getByText('→ RUNS_ON')).toBeInTheDocument();
    // The inverse and transitive flags are the operator-visible half of the
    // direction mapping the connector applies.
    expect(screen.getByText('PART_OF')).toBeInTheDocument();
    expect(screen.getByText('可传递')).toBeInTheDocument();
  });

  it('offers a retry when the load fails, and keeps the table usable', async () => {
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.text('cmdb: database is locked', { status: 500 })),
    );
    renderPage();

    // THE BACKEND'S OWN MESSAGE IS SHOWN: "HTTP 500" would tell the operator
    // nothing they can act on.
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('database is locked');
    expect(within(alert).getByRole('button', { name: /重试/ })).toBeInTheDocument();
  });
});

describe('writes', () => {
  it('disables them for a non-administrator with a reason', async () => {
    const user = userEvent.setup();
    useAuth.setState({ role: 'user' });
    server.use(http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })));
    renderPage();

    expect(await screen.findByRole('button', { name: /新建/ })).toBeDisabled();
    // The row actions live in the overflow menu, like the resource list.
    await user.click(screen.getByRole('button', { name: '关系类型 depends_on 的更多操作' }));
    const menu = await screen.findByRole('menu');
    expect(within(menu).getByRole('menuitem', { name: '编辑' })).toHaveAttribute('aria-disabled', 'true');
    expect(within(menu).getByRole('menuitem', { name: '删除' })).toHaveAttribute('aria-disabled', 'true');
  });

  it('creates one and refreshes the list', async () => {
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.post('/api/v1/cmdb/relation-types', async ({ request }) => {
        const body = await request.json();
        posted.push(body);
        return HttpResponse.json({ id: 3, name: 'contains', color: '' }, { status: 201 });
      }),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: /新建/ }));
    await user.type(screen.getByLabelText('名称'), '  contains  ');
    await user.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(posted).toHaveLength(1));
    // THE NAME IS TRIMMED before it is sent, so a stray space does not become a
    // different dictionary entry.
    expect(posted[0]).toEqual({
      name: 'contains', color: '', category: '', direction: '',
      propagates_default: false, weight_default: 1, inverse_of: '',
      transitive: false, sub_property_of: [], display_name_zh: '',
      display_name_en: '', description: '', deprecated: false,
      replacement: '', revision: 0, display_name_override: '',
    });
    expect(await screen.findByText('已创建')).toBeInTheDocument();
  });

  it('rejects a colour that is not a colour before sending it', async () => {
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.post('/api/v1/cmdb/relation-types', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json({ id: 3, name: 'x', color: '' }, { status: 201 });
      }),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: /新建/ }));
    await user.type(screen.getByLabelText('名称'), 'contains');
    await user.type(screen.getByLabelText('颜色'), 'red-ish');
    await user.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('#rrggbb');
    expect(posted).toHaveLength(0);
    // THE INPUT SURVIVES THE REFUSAL, so the operator fixes the colour instead of
    // retyping the whole form.
    expect(screen.getByLabelText('名称')).toHaveValue('contains');
  });

  it('asks before deleting and does not delete on cancel', async () => {
    const user = userEvent.setup();
    let deleted = 0;
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.delete('/api/v1/cmdb/relation-types/:id', () => {
        deleted += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: '关系类型 depends_on 的更多操作' }));
    await user.click(within(await screen.findByRole('menu')).getByRole('menuitem', { name: '删除' }));
    // THE FIRST CLICK OPENS THE CONFIRMATION; nothing is deleted yet.
    expect(deleted).toBe(0);
    await user.click(screen.getByRole('button', { name: '取消' }));
    expect(deleted).toBe(0);
  });

  it('opens a prefilled edit form from the row menu', async () => {
    const user = userEvent.setup();
    server.use(http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })));
    renderPage();

    await user.click(await screen.findByRole('button', { name: '关系类型 depends_on 的更多操作' }));
    await user.click(within(await screen.findByRole('menu')).getByRole('menuitem', { name: '编辑' }));

    expect(await screen.findByLabelText('名称')).toHaveValue('depends_on');
    expect(screen.getByLabelText('颜色')).toHaveValue('#6366f1');
    expect(screen.getByLabelText('语义分类')).toHaveValue('dependency');
    expect(screen.getByRole('combobox', { name: '方向' })).toHaveTextContent('目标→源');
    expect(screen.getByLabelText('传播权重')).toHaveValue(0.8);
    expect(screen.getByLabelText('中文显示名')).toHaveValue('依赖');
  });

  it('edits every semantic field and sends the full payload', async () => {
    const user = userEvent.setup();
    const updated: unknown[] = [];
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.put('/api/v1/cmdb/relation-types/:id', async ({ request }) => {
        updated.push(await request.json());
        return HttpResponse.json(rows[3]);
      }),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: '关系类型 CONTAINS 的更多操作' }));
    await user.click(within(await screen.findByRole('menu')).getByRole('menuitem', { name: '编辑' }));

    expect(await screen.findByLabelText('反向关系')).toHaveValue('PART_OF');
    expect(screen.getByLabelText('说明')).toHaveValue('');

    await user.clear(screen.getByLabelText('语义分类'));
    await user.type(screen.getByLabelText('语义分类'), 'dependency');
    await user.click(screen.getByRole('combobox', { name: '方向' }));
    await user.click(await screen.findByRole('option', { name: '双向' }));
    await user.clear(screen.getByLabelText('反向关系'));
    await user.type(screen.getByLabelText('反向关系'), 'CONTAINED_BY');
    await user.clear(screen.getByLabelText('传播权重'));
    await user.type(screen.getByLabelText('传播权重'), '0.6');
    await user.click(screen.getByRole('checkbox', { name: '默认传播故障' }));
    await user.type(screen.getByLabelText('子属性'), 'DEPENDS_ON, CALLS');
    await user.type(screen.getByLabelText('英文显示名'), 'Contains');
    await user.type(screen.getByLabelText('列表显示名'), '包含关系');
    await user.type(screen.getByLabelText('说明'), 'whole contains part');
    await user.type(screen.getByLabelText('替代关系'), 'PART_OF');
    await user.click(screen.getByRole('checkbox', { name: '已弃用' }));
    await user.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(updated).toHaveLength(1));
    expect(updated[0]).toEqual({
      name: 'CONTAINS', color: '#0ea5e9', category: 'dependency',
      direction: 'bidirectional', propagates_default: true, weight_default: 0.6,
      inverse_of: 'CONTAINED_BY', transitive: true,
      sub_property_of: ['DEPENDS_ON', 'CALLS'], display_name_zh: '包含',
      display_name_en: 'Contains', description: 'whole contains part',
      deprecated: true, replacement: 'PART_OF', revision: 0,
      display_name_override: '包含关系',
    });
  });

  it('rejects an out-of-range weight before sending it', async () => {
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.post('/api/v1/cmdb/relation-types', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json({ id: 9, name: 'x', color: '' }, { status: 201 });
      }),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: /新建/ }));
    await user.type(screen.getByLabelText('名称'), 'x');
    await user.type(screen.getByLabelText('传播权重'), '1.5');
    await user.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('0–1');
    expect(posted).toHaveLength(0);
  });

  it('opens a prefilled create form from an AI suggestion', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/cmdb/relation-types', () => HttpResponse.json({ items: rows, total: rows.length })),
      http.post('/api/v1/aiops/cmdb/form-assist', () =>
        HttpResponse.json({ kind: 'relation_type', name: 'hosts', color: '#abcdef' }),
      ),
    );
    renderPage();

    await user.click(await screen.findByRole('button', { name: 'AI 生成关系类型' }));
    await user.type(screen.getByLabelText('描述你要填写的内容'), '主机运行虚拟机');
    await user.click(screen.getByRole('button', { name: '生成建议' }));
    await screen.findByText('hosts');
    await user.click(screen.getByRole('button', { name: '接受选中' }));

    expect(await screen.findByLabelText('名称')).toHaveValue('hosts');
    expect(screen.getByLabelText('颜色')).toHaveValue('#abcdef');
  });
});
