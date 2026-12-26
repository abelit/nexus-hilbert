import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';

import { server } from '@/test/msw-server';
import { LayerManagerDialog } from './LayerManagerDialog';
import { ToastProvider } from './Toast';
import { setLayerDefinitions, DEFAULT_LAYERS } from '../lib/ci-layers';

type Layer = {
  code: string;
  name: string;
  name_en: string;
  color: string;
  dark_color: string;
  order: number;
};

const initialLayers: Layer[] = [
  { code: 'L1', name: '业务与产品', name_en: 'Business & products', color: '#2D6D8C', dark_color: '#73BCDC', order: 10 },
  { code: 'L2', name: '应用与逻辑服务', name_en: 'Applications & logical services', color: '#37795A', dark_color: '#77C7A1', order: 20 },
];

function renderDialog(canEdit = true) {
  return render(
    <ToastProvider>
      <LayerManagerDialog open canEdit={canEdit} onClose={() => {}} />
    </ToastProvider>,
  );
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  setLayerDefinitions(DEFAULT_LAYERS);
});

describe('architecture layer manager', () => {
  it('creates, edits, reorders and deletes layers through the API', async () => {
    const user = userEvent.setup();
    let layers = initialLayers.map((layer) => ({ ...layer }));
    const created: unknown[] = [];
    const updated: unknown[] = [];
    const orders: string[][] = [];
    const deleted: string[] = [];
    server.use(
      http.get('/api/v1/cmdb/ci-type-layers', () => HttpResponse.json({ items: layers, total: layers.length })),
      http.post('/api/v1/cmdb/ci-type-layers', async ({ request }) => {
        const body = (await request.json()) as Omit<Layer, 'order'>;
        created.push(body);
        const layer = { ...body, order: (layers.length + 1) * 10 };
        layers = [...layers, layer];
        return HttpResponse.json(layer, { status: 201 });
      }),
      http.put('/api/v1/cmdb/ci-type-layers/order', async ({ request }) => {
        const body = (await request.json()) as { codes: string[] };
        orders.push(body.codes);
        layers = body.codes.map((code, index) => ({
          ...layers.find((layer) => layer.code === code)!,
          order: (index + 1) * 10,
        }));
        return HttpResponse.json({ items: layers, total: layers.length });
      }),
      http.put('/api/v1/cmdb/ci-type-layers/:code', async ({ request, params }) => {
        const body = (await request.json()) as Omit<Layer, 'code' | 'order'>;
        updated.push({ code: params.code, ...body });
        layers = layers.map((layer) => (layer.code === params.code ? { ...layer, ...body } : layer));
        return HttpResponse.json(layers.find((layer) => layer.code === params.code));
      }),
      http.delete('/api/v1/cmdb/ci-type-layers/:code', ({ params }) => {
        deleted.push(String(params.code));
        layers = layers.filter((layer) => layer.code !== params.code);
        return new HttpResponse(null, { status: 204 });
      }),
    );

    renderDialog();
    expect(await screen.findByText('业务与产品')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: '新增层级' }));
    await user.type(screen.getByLabelText('层级编码'), 'l8');
    await user.type(screen.getByLabelText('名称'), '测试层');
    await user.type(screen.getByLabelText('英文名称'), 'Test layer');
    const light = screen.getByLabelText('浅色主题颜色 Hex');
    await user.clear(light);
    await user.type(light, '#123456');
    const dark = screen.getByLabelText('深色主题颜色 Hex');
    await user.clear(dark);
    await user.type(dark, '#abcdef');
    await user.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(screen.getByText('测试层')).toBeInTheDocument());
    expect(created[0]).toMatchObject({
      code: 'L8', name: '测试层', name_en: 'Test layer', color: '#123456', dark_color: '#abcdef',
    });

    await user.click(screen.getByRole('button', { name: '编辑 测试层' }));
    const name = screen.getByLabelText('名称');
    await user.clear(name);
    await user.type(name, '测试层二');
    await user.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.getByText('测试层二')).toBeInTheDocument());
    expect(updated[0]).toMatchObject({ code: 'L8', name: '测试层二' });

    await user.click(screen.getByRole('button', { name: '上移 测试层二' }));
    await waitFor(() => expect(orders).toHaveLength(1));
    expect(orders[0]).toEqual(['L1', 'L8', 'L2']);

    await user.click(screen.getByRole('button', { name: '删除 测试层二' }));
    await user.click(await screen.findByRole('button', { name: '确认' }));
    await waitFor(() => expect(screen.queryByText('测试层二')).not.toBeInTheDocument());
    expect(deleted).toEqual(['L8']);
  });

  it('shows the backend refusal when a layer is still used by a model', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/cmdb/ci-type-layers', () => HttpResponse.json({ items: initialLayers, total: initialLayers.length })),
      http.delete('/api/v1/cmdb/ci-type-layers/:code', () =>
        HttpResponse.json({ message: 'conflict: layer L1 is used by 3 model(s)' }, { status: 409 })),
    );
    renderDialog();
    await screen.findByText('业务与产品');

    await user.click(screen.getByRole('button', { name: '删除 业务与产品' }));
    await user.click(await screen.findByRole('button', { name: '确认' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('conflict: layer L1 is used by 3 model(s)');
  });

  it('disables mutations for callers without admin permission', async () => {
    server.use(
      http.get('/api/v1/cmdb/ci-type-layers', () => HttpResponse.json({ items: initialLayers, total: initialLayers.length })),
    );
    renderDialog(false);
    await screen.findByText('业务与产品');
    expect(screen.getByRole('button', { name: '新增层级' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '编辑 业务与产品' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '删除 业务与产品' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '上移 业务与产品' })).toBeDisabled();
  });
});
