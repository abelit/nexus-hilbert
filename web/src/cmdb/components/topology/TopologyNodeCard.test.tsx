import { render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it } from 'vitest';

import { server } from '@/test/msw-server';

import type { CIType } from '../../api/citype';
import { TopologyNodeCard } from './TopologyNodeCard';

const model: CIType = {
  id: 1,
  name: 'host',
  alias: '主机',
  icon: '',
  enabled: true,
  is_attached: true,
  order: 0,
  parent_ids: [],
};

let attributeRequests = 0;
let showRequests = 0;

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  attributeRequests = 0;
  showRequests = 0;
  server.use(
    http.get('/api/v1/cmdb/ci-types/host/attributes', () => {
      attributeRequests += 1;
      return HttpResponse.json({
        attributes: [
          {
            id: 5,
            name: 'hostname',
            alias: '主机名',
            value_type: '2',
            is_list: false,
            is_index: true,
            is_required: false,
            order: 5,
            default_show: true,
            inherited: false,
            is_password: false,
            is_reference: false,
            storage_table: 'c_value_index_texts',
          },
        ],
      });
    }),
    http.get('/api/v1/cmdb/preferences/ci-types/host/fields', () => {
      showRequests += 1;
      return HttpResponse.json({ type_id: 1, is_subscribed: false, fields: [] });
    }),
    http.get('/api/v1/cmdb/instances/100', () =>
      HttpResponse.json({ ci_id: 100, type_id: 1, values: { hostname: 'host-01' } }),
    ),
    http.get('/api/v1/cmdb/instances/101', () =>
      HttpResponse.json({ ci_id: 101, type_id: 1, values: { hostname: 'host-01' } }),
    ),
  );
});

function renderCard(id = 100) {
  return render(
    <MemoryRouter>
      <TopologyNodeCard node={{ id, typeID: 1, name: `host-${id}` }} model={model} onClose={() => {}} />
    </MemoryRouter>,
  );
}

describe('TopologyNodeCard', () => {
  it('caches model attributes and show fields across node selections', async () => {
    const first = renderCard(100);
    await screen.findByText('主机名');
    expect(attributeRequests).toBe(1);
    expect(showRequests).toBe(1);
    first.unmount();

    renderCard(101);
    await screen.findByText('主机名');
    expect(attributeRequests).toBe(1);
    expect(showRequests).toBe(1);
  });
});
