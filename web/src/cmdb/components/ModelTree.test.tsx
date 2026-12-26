import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it } from 'vitest';

import { useAuth } from '@/store/auth';
import { MODEL_TREE_MODE_STORAGE_KEY, ModelTree } from './ModelTree';

const models = [
  { id: 1, name: 'host', alias: '主机', enabled: true, is_attached: true, order: 0, parent_ids: [], layer: 'L6' },
  { id: 2, name: 'switch', alias: '交换机', enabled: false, is_attached: true, order: 1, parent_ids: [], layer: 'L7' },
  { id: 3, name: 'database', alias: '数据库', enabled: true, is_attached: true, order: 2, parent_ids: [], layer: '' },
];
const groups = [
  { id: 10, name: '服务器', ci_types: [models[0]] },
  { id: 11, name: '网络', ci_types: [models[1]] },
];

beforeEach(() => {
  localStorage.removeItem(MODEL_TREE_MODE_STORAGE_KEY);
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAuth.setState({ token: null, role: 'user' });
});

function renderTree(selectedID?: number) {
  return render(
    <MemoryRouter>
      <ModelTree models={models} groups={groups} selectedID={selectedID} loading={false} />
    </MemoryRouter>,
  );
}

describe('the model tree', () => {
  it('groups models and marks the selected row', async () => {
    renderTree(1);
    expect(screen.getByText('服务器')).toBeInTheDocument();
    expect(screen.getByText('网络')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /主机/ })).toHaveAttribute('aria-current', 'page');
    expect(screen.getByRole('link', { name: /交换机/ })).not.toHaveAttribute('aria-current');
  });

  it('filters across groups without dropping the group context', async () => {
    const user = userEvent.setup();
    renderTree();
    await user.type(screen.getByLabelText('搜索模型'), '交换');

    expect(screen.getByText('网络')).toBeInTheDocument();
    expect(screen.queryByText('服务器')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /交换机/ })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /主机/ })).not.toBeInTheDocument();
  });

  it('offers a create link that the list page turns into the model form', () => {
    renderTree();
    expect(screen.getByRole('link', { name: /新建/ })).toHaveAttribute('href', '/cmdb/models?new=1');
  });

  it('offers drag handles to an administrator when real groups exist', () => {
    useAuth.setState({ token: null, role: 'admin' });
    renderTree();

    expect(screen.getByRole('button', { name: '拖动分组 服务器' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '拖动模型 host' })).toBeInTheDocument();
  });

  it('keeps the tree static for a non-admin', () => {
    renderTree();
    expect(screen.queryByRole('button', { name: /^拖动/ })).not.toBeInTheDocument();
  });

  it('switches to layer sections ordered by the layer catalog and disables group drag', async () => {
    const user = userEvent.setup();
    useAuth.setState({ token: null, role: 'admin' });
    renderTree(1);

    const layerButton = screen.getByRole('button', { name: '层级' });
    await user.click(layerButton);

    expect(layerButton).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: '分组' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByText('计算与平台')).toBeInTheDocument();
    expect(screen.getByText('网络、存储与物理设施')).toBeInTheDocument();
    expect(screen.getByText('未分层')).toBeInTheDocument();
    expect(screen.queryByText('服务器')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /主机/ })).toHaveAttribute('aria-current', 'page');
    expect(screen.queryByRole('button', { name: /^拖动/ })).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /计算与平台/ }));
    expect(screen.queryByRole('link', { name: /主机/ })).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '分组' }));
    expect(screen.getByRole('button', { name: '分组' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('服务器')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '拖动模型 host' })).toBeInTheDocument();
  });

  it('filters models inside their layer sections', async () => {
    const user = userEvent.setup();
    renderTree();
    await user.click(screen.getByRole('button', { name: '层级' }));
    await user.type(screen.getByLabelText('搜索模型'), '交换');

    expect(screen.getByText('网络、存储与物理设施')).toBeInTheDocument();
    expect(screen.queryByText('计算与平台')).not.toBeInTheDocument();
    expect(screen.queryByText('未分层')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /交换机/ })).toBeInTheDocument();
  });

  it('persists the display mode so the detail workspace restores it', async () => {
    const user = userEvent.setup();
    localStorage.setItem(MODEL_TREE_MODE_STORAGE_KEY, 'layer');
    renderTree();

    expect(screen.getByRole('button', { name: '层级' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('计算与平台')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '分组' }));
    expect(localStorage.getItem(MODEL_TREE_MODE_STORAGE_KEY)).toBe('group');
    expect(screen.getByText('服务器')).toBeInTheDocument();
  });

  it('names the no-group bucket 全部模型, the trailing bucket 未分组 and blank groups 未命名分组', () => {
    const { unmount } = render(
      <MemoryRouter>
        <ModelTree models={models} groups={[]} loading={false} />
      </MemoryRouter>,
    );
    expect(screen.getByText('全部模型')).toBeInTheDocument();
    expect(screen.queryByText('其他')).not.toBeInTheDocument();
    unmount();

    render(
      <MemoryRouter>
        <ModelTree
          models={models}
          groups={[
            { id: 10, name: '  ', ci_types: [models[0]] },
          ]}
          loading={false}
        />
      </MemoryRouter>,
    );
    expect(screen.getByText('未命名分组')).toBeInTheDocument();
    expect(screen.getByText('未分组')).toBeInTheDocument();
    expect(screen.queryByText('其他')).not.toBeInTheDocument();
  });
});
