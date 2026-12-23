import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import SettingsInfraSync from './InfraSync';

function renderPage() {
  return render(<MemoryRouter><SettingsInfraSync /></MemoryRouter>);
}

const getMock = vi.fn();
const updateMock = vi.fn();

vi.mock('@/api/infraSync', () => ({
  getInfraSyncSettings: () => getMock(),
  updateInfraSyncSettings: (input: unknown) => updateMock(input),
}));

const baseSettings = {
  enabled: true,
  interval_seconds: 300,
  dry_run: false,
  device_model: 'host',
  k8s_cluster_model: 'k8s_cluster',
  k8s_node_model: 'k8s_node',
  models_ready: { host: true, k8s_cluster: false, k8s_node: true },
};

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  getMock.mockReset().mockResolvedValue(baseSettings);
  updateMock.mockReset();
});

describe('infrastructure sync settings', () => {
  it('loads settings and shows model readiness', async () => {
    renderPage();
    expect(await screen.findByDisplayValue('300')).toHaveValue(300);
    expect(screen.getByDisplayValue('host')).toBeInTheDocument();
    expect(screen.getAllByText('模型已就绪')).toHaveLength(2);
    expect(screen.getByText('CMDB 中不存在该模型')).toBeInTheDocument();
  });

  it('saves controls and model mapping', async () => {
    updateMock.mockResolvedValue({
      ...baseSettings,
      enabled: false,
      dry_run: true,
      interval_seconds: 120,
      device_model: 'host_v2',
    });
    const user = userEvent.setup();
    renderPage();

    const interval = await screen.findByLabelText('同步周期（秒）');
    await user.clear(interval);
    await user.type(interval, '120');
    await user.click(screen.getByRole('switch', { name: '启用周期同步' }));
    await user.click(screen.getByRole('switch', { name: '演练模式（dry-run）' }));
    const host = screen.getByLabelText('主机模型');
    await user.clear(host);
    await user.type(host, 'host_v2');
    await user.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(updateMock).toHaveBeenCalledWith({
        enabled: false,
        interval_seconds: 120,
        dry_run: true,
        device_model: 'host_v2',
        k8s_cluster_model: 'k8s_cluster',
        k8s_node_model: 'k8s_node',
      }),
    );
    expect(await screen.findByText('已保存')).toBeInTheDocument();
  });

  it('rejects an invalid interval before saving', async () => {
    const user = userEvent.setup();
    renderPage();
    const interval = await screen.findByLabelText('同步周期（秒）');
    await user.clear(interval);
    await user.type(interval, '3');
    await user.click(screen.getByRole('button', { name: '保存' }));
    expect(await screen.findByText(/同步周期必须是/)).toBeInTheDocument();
    expect(updateMock).not.toHaveBeenCalled();
  });

  it('surfaces a CMDB readiness error', async () => {
    getMock.mockResolvedValue({ ...baseSettings, models_ready: undefined, models_ready_error: 'cmdb_unavailable' });
    renderPage();
    expect((await screen.findAllByText('CMDB 不可用，无法确认')).length).toBeGreaterThan(0);
    expect(screen.getByText(/无法从 CMDB 读取模型列表/)).toBeInTheDocument();
  });
});
