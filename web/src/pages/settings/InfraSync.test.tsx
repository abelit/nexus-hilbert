import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import SettingsInfraSync from './InfraSync';
import { selectOption } from '@/test/select-option';

const getMock = vi.fn();
const updateMock = vi.fn();
const listTypesMock = vi.fn();
const listTypeAttributesMock = vi.fn();

vi.mock('@/api/infraSync', () => ({
  getInfraSyncSettings: () => getMock(),
  updateInfraSyncSettings: (input: unknown) => updateMock(input),
}));

vi.mock('@/cmdb/api/citype', () => ({
  listCITypes: () => listTypesMock(),
  listTypeAttributes: (ref: string | number) => listTypeAttributesMock(ref),
}));

function attr(name: string, alias: string, ownership = 'source_owned', extra: Record<string, unknown> = {}) {
  return {
    id: Math.floor(Math.random() * 100000),
    name,
    alias,
    value_type: '2',
    is_choice: false,
    is_list: false,
    is_unique: false,
    is_index: true,
    is_link: false,
    is_password: false,
    is_sortable: false,
    is_dynamic: false,
    is_bool: false,
    is_file: false,
    is_reference: false,
    is_computed: false,
    has_compute_script: false,
    has_choice_web_hook: false,
    has_choice_other: false,
    is_indexed: true,
    storage_table: 'c_value_index_texts',
    is_required: false,
    order: 0,
    default_show: true,
    ownership,
    inherited: false,
    ...extra,
  };
}

function attrsFor(name: string) {
  const unique = attr('external_id', '外部 ID', 'source_owned', { is_unique: true, is_required: true });
  const aliases: Record<string, string> = {
    name: '名称', description: '描述', hostname: '主机名', device_environment: '环境', os: '操作系统', os_version: '系统版本',
    arch: '架构', kernel_version: '内核版本', ip_address: 'IP 地址', cpu_count: 'CPU 数', mem_total_bytes: '内存',
    disk_total_bytes: '磁盘', roles: '角色', device_kind: '设备类型', vendor: '厂商', model: '型号', serial_number: '序列号',
    management_address: '管理地址', sys_name: '系统名', sys_description: '系统描述', snmp_engine_id: 'SNMP Engine',
    lldp_chassis_id: 'LLDP Chassis', lldp_chassis_subtype: 'LLDP Subtype', bridge_base_mac: '桥接 MAC',
    cluster_uid: '集群 UID', version: '版本', mode: '模式', node_uid: '节点 UID', node_name: '节点名',
    provider_id: 'Provider', kubelet_version: 'Kubelet', capacity_json: '容量', allocatable_json: '可分配',
  };
  const attrs = Object.entries(aliases).map(([key, alias]) => attr(key, alias, key === 'vendor' && name === 'bad_model' ? 'curated' : 'source_owned'));
  return { type_id: 1, unique_id: unique.id, unique: 'external_id', attributes: [unique, ...attrs] };
}

function baseSettings() {
  const catalog = [
    {
      key: 'device', default_target_model: 'host',
      fields: [
        { key: 'name', default_target: 'name', value_type: 'text' },
        { key: 'hostname', default_target: 'hostname', value_type: 'text' },
        { key: 'environment', default_target: 'device_environment', value_type: 'text' },
      ],
    },
    {
      key: 'network_device', default_target_model: 'network_device',
      fields: [
        { key: 'name', default_target: 'name', value_type: 'text' },
        { key: 'vendor', default_target: 'vendor', value_type: 'text' },
        { key: 'serial_number', default_target: 'serial_number', value_type: 'text' },
      ],
    },
    {
      key: 'k8s_cluster', default_target_model: 'k8s_cluster',
      fields: [
        { key: 'cluster_uid', default_target: 'cluster_uid', value_type: 'text' },
        { key: 'name', default_target: 'name', value_type: 'text' },
      ],
    },
    {
      key: 'k8s_node', default_target_model: 'k8s_node',
      fields: [{ key: 'node_uid', default_target: 'node_uid', value_type: 'text' }],
    },
  ];
  return {
    enabled: true,
    interval_seconds: 300,
    dry_run: false,
    sources: [
      { source_type: 'device', enabled: true, target_model: 'host', fields: [
        { source: 'name', target: 'name' },
        { source: 'environment', target: 'device_environment' },
      ] },
      { source_type: 'network_device', enabled: true, target_model: 'network_device', fields: [
        { source: 'vendor', target: 'vendor' },
        { source: 'serial_number', target: 'serial_number' },
      ] },
      { source_type: 'k8s_cluster', enabled: true, target_model: 'k8s_cluster', fields: [
        { source: 'cluster_uid', target: 'cluster_uid' },
      ] },
    ],
    source_catalog: catalog,
    source_readiness: {},
  };
}

function renderPage() {
  return render(<MemoryRouter><SettingsInfraSync /></MemoryRouter>);
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  getMock.mockReset().mockResolvedValue(baseSettings());
  updateMock.mockReset();
  listTypesMock.mockReset().mockResolvedValue([
    { id: 1, name: 'host', alias: '主机', enabled: true, is_attached: true, order: 0, parent_ids: [] },
    { id: 2, name: 'network_device', alias: '网络设备', enabled: true, is_attached: true, order: 0, parent_ids: [] },
    { id: 3, name: 'k8s_cluster', alias: 'K8s 集群', enabled: true, is_attached: true, order: 0, parent_ids: [] },
    { id: 4, name: 'custom_host', alias: '自定义主机', enabled: true, is_attached: true, order: 0, parent_ids: [] },
  ]);
  listTypeAttributesMock.mockReset().mockImplementation(async (ref: string | number) => attrsFor(String(ref)));
});

describe('infrastructure sync settings', () => {
  it('loads source models, target models, and field mappings', async () => {
    renderPage();
    expect(await screen.findByDisplayValue('300')).toBeInTheDocument();
    expect(await screen.findByRole('combobox', { name: '基础设施模型 1' })).toHaveTextContent('主机设备 (device)');
    expect(await screen.findByRole('combobox', { name: '主机设备 (device) 目标 CMDB 模型' })).toHaveTextContent('主机 (host)');
    expect((await screen.findAllByText('网络设备 (network_device)')).length).toBeGreaterThan(0);
    expect(screen.getAllByText('模型与字段映射已就绪').length).toBeGreaterThanOrEqual(3);
    expect(listTypeAttributesMock).toHaveBeenCalledWith('host');
    expect(listTypeAttributesMock).toHaveBeenCalledWith('network_device');
    expect(listTypeAttributesMock).toHaveBeenCalledWith('k8s_cluster');
  });

  it('keeps field mappings collapsed until the user opens them', async () => {
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole('combobox', { name: '基础设施模型 1' });
    expect(screen.queryByRole('combobox', { name: '第 1 行源字段' })).not.toBeInTheDocument();
    expect(screen.getAllByText(/已配置 \d+ 个字段/).length).toBeGreaterThanOrEqual(3);
    const viewButton = screen.getAllByRole('button', { name: '查看字段映射' })[0];
    expect(viewButton).toHaveAttribute('aria-expanded', 'false');
    await user.click(viewButton);
    expect(await screen.findByRole('combobox', { name: '第 1 行源字段' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: '收起字段映射' }));
    await waitFor(() => expect(screen.queryByRole('combobox', { name: '第 1 行源字段' })).not.toBeInTheDocument());
  });

  it('changes the target CMDB model and saves source field mappings', async () => {
    const settings = baseSettings();
    updateMock.mockResolvedValue({ ...settings, sources: [{ ...settings.sources[0], target_model: 'custom_host' }, ...settings.sources.slice(1)] });
    const user = userEvent.setup();
    renderPage();
    const target = await screen.findByRole('combobox', { name: '主机设备 (device) 目标 CMDB 模型' });
    await selectOption(target, '自定义主机 (custom_host)');
    await waitFor(() => expect(listTypeAttributesMock).toHaveBeenCalledWith('custom_host'));
    const hostCard = target.closest('section');
    expect(hostCard).not.toBeNull();
    await user.click(await within(hostCard!).findByRole('button', { name: '查看字段映射' }));
    await user.click(await within(hostCard!).findByRole('button', { name: '添加字段映射' }));
    await user.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(updateMock).toHaveBeenCalled());
    const payload = updateMock.mock.calls[0][0];
    expect(payload.sources[0].target_model).toBe('custom_host');
    expect(payload.sources[0].fields).toHaveLength(3);
    expect(await screen.findByText('已保存')).toBeInTheDocument();
  });

  it('adds and removes infrastructure model mappings', async () => {
    const user = userEvent.setup();
    renderPage();
    await screen.findAllByText('K8s 集群 (k8s_cluster)');
    await user.click(screen.getByRole('button', { name: '添加基础设施模型映射' }));
    expect((await screen.findAllByText('K8s 节点 (k8s_node)')).length).toBeGreaterThan(0);
    await user.click(screen.getByRole('button', { name: '移除 K8s 节点 (k8s_node) 映射' }));
    await waitFor(() => expect(screen.queryAllByText('K8s 节点 (k8s_node)')).toHaveLength(0));
  });

  it('shows ownership problems for invalid target attributes', async () => {
    const settings = baseSettings();
    settings.sources[1].target_model = 'bad_model';
    getMock.mockResolvedValue(settings);
    listTypesMock.mockResolvedValue([
      { id: 1, name: 'host', alias: '主机', enabled: true, is_attached: true, order: 0, parent_ids: [] },
      { id: 2, name: 'network_device', alias: '网络设备', enabled: true, is_attached: true, order: 0, parent_ids: [] },
      { id: 3, name: 'k8s_cluster', alias: 'K8s 集群', enabled: true, is_attached: true, order: 0, parent_ids: [] },
      { id: 5, name: 'bad_model', alias: '问题模型', enabled: true, is_attached: true, order: 0, parent_ids: [] },
    ]);
    renderPage();
    expect(await screen.findByText(/属性 vendor 的 ownership 必须是 source_owned/)).toBeInTheDocument();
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
});
