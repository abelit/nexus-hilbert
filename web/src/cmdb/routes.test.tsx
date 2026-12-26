import { render, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { server } from '@/test/msw-server';

import { AssistantRoute, useAssistantSource } from '@/lib/assistantPage';
import { useCMDBAssistantFacts } from './lib/assistantFacts';
import { DEFAULT_LAYERS, getLayerDefinitions, setLayerDefinitions } from './lib/ci-layers';
import { PageShell } from './routes';

function FactsChild() {
  useCMDBAssistantFacts({ model_id: 7, filter: 'host' });
  return <div />;
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAssistantSource.setState({ route: '', snapshot: null });
  server.use(http.get('/api/v1/cmdb/ci-type-layers', () => HttpResponse.json({ items: [], total: 0 })));
});

afterEach(() => {
  setLayerDefinitions(DEFAULT_LAYERS);
});

describe('CMDB assistant page context', () => {
  it('registers the current page so the assistant can send', async () => {
    render(
      <MemoryRouter initialEntries={['/cmdb/models']}>
        <AssistantRoute.Provider value="route-key">
          <PageShell>
            <div>page</div>
          </PageShell>
        </AssistantRoute.Provider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(useAssistantSource.getState().snapshot?.page).toBe('模型配置'));
    expect(useAssistantSource.getState().snapshot?.fields.route).toBe('/cmdb/models');
  });

  it('registers the quality page label for the assistant', async () => {
    render(
      <MemoryRouter initialEntries={['/cmdb/quality']}>
        <AssistantRoute.Provider value="route-key">
          <PageShell>
            <div>quality</div>
          </PageShell>
        </AssistantRoute.Provider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(useAssistantSource.getState().snapshot?.page).toBe('数据质量'));
    expect(useAssistantSource.getState().snapshot?.fields.route).toBe('/cmdb/quality');
  });

  it('merges page-specific facts into the snapshot', async () => {
    render(
      <MemoryRouter initialEntries={['/cmdb/models']}>
        <AssistantRoute.Provider value="route-key">
          <PageShell>
            <FactsChild />
          </PageShell>
        </AssistantRoute.Provider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(useAssistantSource.getState().snapshot?.fields.model_id).toBe('7'));
    expect(useAssistantSource.getState().snapshot?.fields.filter).toBe('host');
    expect(useAssistantSource.getState().snapshot?.fields.route).toBe('/cmdb/models');
  });

  it('loads the configured layer catalog for the page shell', async () => {
    const layer = { code: 'L9', name: '自定义层', name_en: 'Custom layer', color: '#010203', dark_color: '#AABBCC', order: 10 };
    server.use(http.get('/api/v1/cmdb/ci-type-layers', () => HttpResponse.json({ items: [layer], total: 1 })));
    render(
      <MemoryRouter initialEntries={['/cmdb/models']}>
        <AssistantRoute.Provider value="route-key">
          <PageShell>
            <div>page</div>
          </PageShell>
        </AssistantRoute.Provider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(getLayerDefinitions()).toEqual([layer]));
    const style = document.querySelector('style[data-cmdb-layer-theme]');
    expect(style?.textContent).toContain('.cmdb-layer[data-layer="L9"]');
    expect(style?.textContent).toContain('#010203');
  });
});
