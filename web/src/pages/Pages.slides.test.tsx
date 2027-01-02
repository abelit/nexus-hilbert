import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { HostedPage } from '@/api/pages';
import PagesPage from './Pages';
import { server } from '@/test/msw-server';
import { useAuth } from '@/store/auth';

vi.stubGlobal('ResizeObserver', class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
});

const pageItem: HostedPage = {
  id: 'aaaaaaaaaaaaaaaaaaaaaaaa',
  title: '巡检页面',
  kind: 'page',
  created_at: '2026-08-20T00:00:00Z',
  url: '/api/pages/aaaaaaaaaaaaaaaaaaaaaaaa',
  source: 'chat',
};

const slideItem: HostedPage = {
  id: 'bbbbbbbbbbbbbbbbbbbbbbbb',
  title: '周报演示',
  kind: 'slides',
  slide_count: 6,
  created_at: '2026-08-20T00:00:00Z',
  url: '/api/pages/bbbbbbbbbbbbbbbbbbbbbbbb',
  source: 'workflow',
};

function usePagesHandlers(items: HostedPage[] = [pageItem, slideItem]) {
  const metaRequests: string[] = [];
  server.use(
    http.get('/api/v1/pages', () => HttpResponse.json({ items, total: items.length })),
    http.get('/api/pages/:id', () => HttpResponse.text('<!doctype html><html><body><main>slide-one</main></body></html>')),
    http.get('/api/v1/pages/:id', ({ params }) => {
      metaRequests.push(String(params.id));
      const hit = items.find((item) => item.id === params.id);
      return hit ? HttpResponse.json(hit) : HttpResponse.json({ error: 'not found' }, { status: 404 });
    }),
  );
  return { metaRequests };
}

function LocationView() {
  const location = useLocation();
  return <div data-testid="location">{location.pathname}{location.search}</div>;
}

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/pages" element={<PagesPage />} />
        <Route path="/pages/:id" element={<PagesPage />} />
      </Routes>
      <LocationView />
    </MemoryRouter>,
  );
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAuth.setState({ token: 'test-token', refreshToken: null, email: 'ops@example.com', role: 'admin' });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('Pages slides tab', () => {
  it('keeps slides off the pages tab and lists them under 演示', async () => {
    usePagesHandlers();
    renderAt('/pages');

    expect(await screen.findByText('巡检页面')).toBeInTheDocument();
    expect(screen.queryByText('周报演示')).not.toBeInTheDocument();
    expect(screen.getByRole('tab', { name: '页面' })).toHaveAttribute('aria-selected', 'true');

    fireEvent.click(screen.getByRole('tab', { name: '演示' }));

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    expect(screen.getByText('6 页')).toBeInTheDocument();
    expect(screen.queryByText('巡检页面')).not.toBeInTheDocument();
    expect(screen.getByRole('tab', { name: '演示' })).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('button', { name: '删除' })).toBeInTheDocument();
  });

  it('shows the first-run empty state without a create action', async () => {
    usePagesHandlers([pageItem]);
    renderAt('/pages?tab=slides');

    expect(await screen.findByText('还没有生成的演示文稿')).toBeInTheDocument();
    expect(screen.getByText(/用 create_slides 生成/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /创建|新建|生成/ })).not.toBeInTheDocument();
  });

  it('offers clear filters when the slides search has no match', async () => {
    usePagesHandlers([slideItem]);
    const user = userEvent.setup();
    renderAt('/pages?tab=slides');

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    await act(async () => {
      await user.type(screen.getByPlaceholderText('搜索演示…'), 'zzz');
    });

    expect(await screen.findByText('无匹配的演示文稿')).toBeInTheDocument();
    expect(screen.queryByText('周报演示')).not.toBeInTheDocument();

    await act(async () => {
      await user.click(screen.getByRole('button', { name: '清除筛选' }));
    });

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('搜索演示…')).toHaveValue('');
  });

  it('opens a slides deep link on the 演示 tab with the sandboxed viewer and returns to the tab on close', async () => {
    const { metaRequests } = usePagesHandlers();
    renderAt('/pages/bbbbbbbbbbbbbbbbbbbbbbbb');

    const dialog = await screen.findByRole('dialog', { name: '周报演示' });
    expect(metaRequests).toContain('bbbbbbbbbbbbbbbbbbbbbbbb');
    // The open dialog makes the page behind it inert; query the active tab hidden.
    expect(screen.getByRole('tab', { name: '演示', hidden: true })).toHaveAttribute('aria-selected', 'true');

    const frame = await within(dialog).findByTitle('周报演示');
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(frame).toHaveAttribute('allowfullscreen');

    fireEvent.click(within(dialog).getByRole('button', { name: '关闭' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByTestId('location')).toHaveTextContent('/pages?tab=slides');
  });

  it('hides the delete action on slide cards for viewers', async () => {
    useAuth.setState({ role: 'viewer' });
    usePagesHandlers();
    renderAt('/pages?tab=slides');

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '删除' })).not.toBeInTheDocument();
  });

  it('downloads the slide HTML as a sanitized .html file', async () => {
    usePagesHandlers([slideItem]);
    const createObjectURL = vi.fn((_blob: Blob) => 'blob:slide');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    renderAt('/pages?tab=slides');

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '下载 HTML' }));

    await waitFor(() => expect(createObjectURL).toHaveBeenCalledTimes(1));
    expect(createObjectURL.mock.calls[0]?.[0].type).toBe('text/html;charset=utf-8');
    const anchor = click.mock.instances[0] as unknown as HTMLAnchorElement | undefined;
    expect(anchor?.download).toBe('周报演示.html');
    await waitFor(() => expect(revokeObjectURL).toHaveBeenCalledWith('blob:slide'));
  });

  it('surfaces slide download failures in the page error banner', async () => {
    usePagesHandlers([slideItem]);
    server.use(http.get('/api/pages/:id', () => HttpResponse.text('nope', { status: 500 })));
    renderAt('/pages?tab=slides');

    expect(await screen.findByText('周报演示')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '下载 HTML' }));

    expect(await screen.findByText('page bbbbbbbbbbbbbbbbbbbbbbbb: 500')).toBeInTheDocument();
  });

  it('shows preview download failures inside the preview modal', async () => {
    usePagesHandlers([slideItem]);
    renderAt('/pages/bbbbbbbbbbbbbbbbbbbbbbbb');

    const dialog = await screen.findByRole('dialog', { name: '周报演示' });
    await within(dialog).findByTitle('周报演示');
    server.use(http.get('/api/pages/:id', () => HttpResponse.text('nope', { status: 500 })));

    fireEvent.click(within(dialog).getByRole('button', { name: '下载 HTML' }));

    expect(await within(dialog).findByText('page bbbbbbbbbbbbbbbbbbbbbbbb: 500')).toBeInTheDocument();
  });
});
