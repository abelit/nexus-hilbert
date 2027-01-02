// Skills 页面测试 — 覆盖「点击行打开只读详情弹窗」链路：
// 完整描述（列表里被 line-clamp 截断）、参数表、不可编辑提示。
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { createSession } from '@/api/chat';
import SkillsPage from './Skills';
import { server } from '@/test/msw-server';

const authState = vi.hoisted(() => ({ role: 'admin' }));

vi.mock('@/store/auth', () => ({
  useAuth: Object.assign(
    <T,>(selector: (s: { role: string }) => T): T => selector({ role: authState.role }),
    { getState: () => ({ logout: () => {} }) },
  ),
  getToken: () => null,
  getRefreshToken: () => null,
}));

vi.mock('@/api/chat', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/chat')>();
  return {
    ...actual,
    createSession: vi.fn(),
    listModels: vi.fn().mockResolvedValue({ providers: [], default: null }),
  };
});

function LocationProbe() {
  const loc = useLocation();
  return <div data-testid="location">{loc.pathname}</div>;
}

const longDesc =
  'Analyze database health and performance from Nexus Hilbert database metrics sources. ' +
  'Use this as the first tool for any MySQL question that exporter metrics can cover.';

const skills = [
  {
    key: 'analyze_database_status',
    name: 'analyze_database_status',
    description: longDesc,
    class: 'safe',
    scope: 'manager',
    category: 'agent',
    params: [
      { name: 'device_id', type: 'int', required: true, desc: '目标设备 id' },
      { name: 'window', type: 'duration', default: '15m', desc: '分析时间窗' },
    ],
    result_preview: '{summary, findings[]}',
  },
];

describe('SkillsPage', () => {
  beforeEach(() => {
    authState.role = 'admin';
    vi.mocked(createSession).mockReset();
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    server.use(
      http.get('/api/v1/skills', () =>
        HttpResponse.json({ items: skills, total: skills.length }),
      ),
      http.get('/api/v1/flow-tools', () =>
        HttpResponse.json({ items: [], total: 0 }),
      ),
    );
  });

  it('点击技能行打开只读详情弹窗', async () => {
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    // 名称与 key 同文案（列表里各渲染一次），点第一个（名称）即可
    await userEvent.click((await screen.findAllByText('analyze_database_status'))[0]);

    // 弹窗：完整描述不再截断（列表行 line-clamp + 弹窗正文各一份），
    // 参数表逐行展示
    expect(await screen.findAllByText(longDesc)).toHaveLength(2);
    expect(screen.getByText('device_id')).toBeInTheDocument();
    expect(screen.getByText('目标设备 id')).toBeInTheDocument();
    expect(screen.getByText('15m')).toBeInTheDocument();
    expect(screen.getByText('{summary, findings[]}')).toBeInTheDocument();
    // 只读定位：明示技能由代码定义、没有编辑入口
    expect(screen.getByText(/不可在线编辑/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /保存|编辑/ })).not.toBeInTheDocument();
  });

  it('把 CMDB 工具归入 CMDB 分组，不落到其他', async () => {
    const cmdbSkills = [
      {
        key: 'cmdb_search_ci',
        name: 'cmdb_search_ci',
        description: '按 CMDB 查询语法搜索配置项。',
        class: 'safe',
        scope: 'manager',
        category: 'cmdb',
        params: [],
      },
      {
        key: 'cmdb_relation_graph',
        name: 'cmdb_relation_graph',
        description: '绘制配置项的关系拓扑图。',
        class: 'safe',
        scope: 'manager',
        category: 'cmdb',
        params: [],
      },
    ];
    server.use(
      http.get('/api/v1/skills', () =>
        HttpResponse.json({ items: cmdbSkills, total: cmdbSkills.length }),
      ),
    );

    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );

    // 分组标题、筛选 chip 都叫 CMDB；没有「其他」分组
    expect((await screen.findAllByText('CMDB')).length).toBeGreaterThan(0);
    expect(screen.queryByText('其他')).not.toBeInTheDocument();
    expect(screen.getAllByText('cmdb_search_ci').length).toBeGreaterThan(0);
    expect(screen.getAllByText('cmdb_relation_graph').length).toBeGreaterThan(0);
  });

  it('admin 看到新建技能与 AI 创建，非 admin 看不到', async () => {
    const { unmount } = render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    expect(await screen.findByRole('button', { name: /新建技能/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /AI 创建/ })).toBeInTheDocument();
    unmount();

    authState.role = 'user';
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    expect((await screen.findAllByText('analyze_database_status')).length).toBeGreaterThan(0);
    expect(screen.queryByRole('button', { name: /新建技能/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /AI 创建/ })).not.toBeInTheDocument();
  });

  it('创建自定义技能发送结构化字段并刷新目录', async () => {
    let listCalls = 0;
    let created: unknown = null;
    server.use(
      http.get('/api/v1/skills', () => {
        listCalls++;
        return HttpResponse.json({ items: skills, total: skills.length });
      }),
      http.post('/api/v1/skills/custom', async ({ request }) => {
        created = await request.json();
        return HttpResponse.json(
          { name: 'my_skill', description: 'desc', source: 'manual', content: '---\nname: my_skill\n---' },
          { status: 201 },
        );
      }),
    );
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    await userEvent.click(await screen.findByRole('button', { name: /新建技能/ }));
    await userEvent.type(screen.getByLabelText('名称'), 'my_skill');
    await userEvent.type(screen.getByLabelText('描述'), 'desc');
    await userEvent.type(screen.getByLabelText('适用场景'), 'when');
    await userEvent.type(screen.getByLabelText('关键词'), 'a, b');
    await userEvent.type(screen.getByLabelText('正文'), '# Body');
    const before = listCalls;
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(created).not.toBeNull());
    expect(created).toEqual({
      name: 'my_skill',
      description: 'desc',
      when_to_use: 'when',
      activation: { mode: 'always', keywords: ['a', 'b'] },
      body: '# Body',
    });
    await waitFor(() => expect(listCalls).toBeGreaterThan(before));
  });

  it('高级 Markdown 保存发送 content', async () => {
    let created: unknown = null;
    server.use(
      http.post('/api/v1/skills/custom', async ({ request }) => {
        created = await request.json();
        return HttpResponse.json({ name: 'md_skill', source: 'manual', content: 'x' }, { status: 201 });
      }),
    );
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    await userEvent.click(await screen.findByRole('button', { name: /新建技能/ }));
    await userEvent.type(screen.getByLabelText('名称'), 'md_skill');
    await userEvent.click(screen.getByRole('tab', { name: /高级 Markdown/ }));
    const raw = screen.getByLabelText('SKILL.md');
    await userEvent.clear(raw);
    const content = '---\nname: md_skill\ndescription: raw\n---\n\n# Raw\n';
    await userEvent.type(raw, content);
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(created).not.toBeNull());
    expect(created).toEqual({ name: 'md_skill', content });
  });

  it('editable 行提供编辑与删除，删除确认后调用 DELETE', async () => {
    const customSkills = [
      {
        key: 'my_custom',
        name: 'my_custom',
        description: 'custom skill',
        class: 'safe',
        scope: 'manager',
        category: 'skill',
        params: [],
        inventory_only: true,
        editable: true,
      },
    ];
    let deletedPath = '';
    server.use(
      http.get('/api/v1/skills', () => HttpResponse.json({ items: customSkills, total: 1 })),
      http.get('/api/v1/skills/custom/my_custom', () =>
        HttpResponse.json({
          name: 'my_custom',
          description: 'custom skill',
          body: '# Body',
          content: '---\nname: my_custom\ndescription: custom skill\n---\n\n# Body\n',
          source: 'manual',
        }),
      ),
      http.delete('/api/v1/skills/custom/:name', ({ params }) => {
        deletedPath = `/api/v1/skills/custom/${String(params.name)}`;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    expect(await screen.findByRole('button', { name: /编辑/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /删除/ })).toBeInTheDocument();

    // Editing opens the modal preloaded from GET /v1/skills/custom/{name}.
    await userEvent.click(screen.getByRole('button', { name: /编辑/ }));
    await waitFor(() => expect((screen.getByLabelText('描述') as HTMLInputElement).value).toBe('custom skill'));
    await userEvent.click(screen.getByRole('button', { name: '取消' }));

    await userEvent.click(screen.getByRole('button', { name: /删除/ }));
    await userEvent.click(await screen.findByRole('button', { name: '确认' }));
    await waitFor(() => expect(deletedPath).toBe('/api/v1/skills/custom/my_custom'));
  });

  it('AI 创建调用 createSession 并导航到新会话', async () => {
    vi.mocked(createSession).mockResolvedValue({ id: 'sess-ai' } as Awaited<ReturnType<typeof createSession>>);
    render(
      <MemoryRouter>
        <SkillsPage />
        <LocationProbe />
      </MemoryRouter>,
    );
    await userEvent.click(await screen.findByRole('button', { name: /AI 创建/ }));
    await waitFor(() => expect(screen.getByTestId('location').textContent).toBe('/chat/sess-ai'));
    expect(createSession).toHaveBeenCalledWith(expect.objectContaining({ agent_id: 'default' }));
  });

  it('详情弹窗容忍 params 为 null 的运行时技能', async () => {
    const runtimeSkills = [
      {
        key: 'chat_skill',
        name: 'chat_skill',
        description: 'chat skill description',
        class: 'safe',
        scope: 'manager',
        category: 'skill',
        params: null,
        inventory_only: true,
      },
    ];
    server.use(
      http.get('/api/v1/skills', () => HttpResponse.json({ items: runtimeSkills, total: 1 })),
    );
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    const rows = await screen.findAllByText('chat_skill');
    await userEvent.click(rows[rows.length - 1]);
    expect(await screen.findAllByText('chat skill description')).toHaveLength(2);
    expect(screen.getAllByText('仅 AI 调用').length).toBeGreaterThan(0);
  });

  it('高级 Markdown 模板包含激活配置、YAML 安全转义并同步名称', async () => {
    render(
      <MemoryRouter>
        <SkillsPage />
      </MemoryRouter>,
    );
    await userEvent.click(await screen.findByRole('button', { name: /新建技能/ }));
    await userEvent.type(screen.getByLabelText('名称'), 'md_skill');
    await userEvent.type(screen.getByLabelText('描述'), 'Run when: production');
    await userEvent.type(screen.getByLabelText('关键词'), 'alpha, beta');
    await userEvent.click(screen.getByRole('tab', { name: /高级 Markdown/ }));
    const raw = screen.getByLabelText('SKILL.md') as HTMLTextAreaElement;
    await waitFor(() => expect(raw.value).toContain("name: md_skill"));
    expect(raw.value).toMatch(/description: ['"]Run when: production['"]/);
    expect(raw.value).toContain('activation:');
    expect(raw.value).toContain('alpha');
    expect(raw.value).toContain('beta');

    // Typing the name while the raw template is untouched keeps the name in sync.
    await userEvent.clear(screen.getByLabelText('名称'));
    await userEvent.type(screen.getByLabelText('名称'), 'renamed_skill');
    await waitFor(() => expect(raw.value).toContain('name: renamed_skill'));
  });
});
