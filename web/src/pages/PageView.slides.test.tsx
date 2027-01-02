import { render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getPage: vi.fn(),
  fetchPageHTML: vi.fn(),
}));

vi.mock('@/api/pages', () => ({
  getPage: mocks.getPage,
  fetchPageHTML: mocks.fetchPageHTML,
}));

import PageView from './PageView';

function renderView() {
  return render(
    <MemoryRouter initialEntries={['/pages/slide1/view']}>
      <Routes>
        <Route path="/pages/:id/view" element={<PageView />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  mocks.getPage.mockReset();
  mocks.fetchPageHTML.mockReset();
  document.title = 'original';
});

describe('PageView artifact kind routing', () => {
  it('renders script-enabled presentation viewer for slides artifacts', async () => {
    mocks.getPage.mockResolvedValue({ id: 'slide1', title: 'Deck', kind: 'slides', slide_count: 3 });
    mocks.fetchPageHTML.mockResolvedValue('<!doctype html><html><body>slide</body></html>');

    renderView();

    const frame = await screen.findByTitle('Deck');
    expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin');
    expect(mocks.getPage).toHaveBeenCalledWith('slide1');
    expect(mocks.fetchPageHTML).toHaveBeenCalledWith('slide1');
    await waitFor(() => expect(document.title).toBe('Deck'));
  });

  it('keeps scripts disabled for plain page artifacts and uses the fetched title', async () => {
    mocks.getPage.mockResolvedValue({ id: 'slide1', title: 'Report', kind: 'page' });
    mocks.fetchPageHTML.mockResolvedValue('<!doctype html><html><body>report</body></html>');

    renderView();

    const frame = await screen.findByTitle('Report');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-scripts');
    await waitFor(() => expect(document.title).toBe('Report'));
  });

  it('degrades to the plain page viewer when metadata fetch fails', async () => {
    mocks.getPage.mockRejectedValue(new Error('404'));
    mocks.fetchPageHTML.mockResolvedValue('<!doctype html><html><body>legacy report</body></html>');

    renderView();

    const frame = await screen.findByTitle('page');
    expect(frame.getAttribute('sandbox')).not.toContain('allow-scripts');
    expect(mocks.fetchPageHTML).toHaveBeenCalledWith('slide1');
  });
});
