import { describe, expect, it } from 'vitest';
import { HttpResponse, http } from 'msw';

import { server } from '@/test/msw-server';

import { getPage } from './pages';

describe('pages api', () => {
  it('fetches artifact metadata including slides kind', async () => {
    server.use(
      http.get('/api/v1/pages/abc', () => HttpResponse.json({
        id: 'abc',
        title: 'Deck',
        kind: 'slides',
        slide_count: 3,
      })),
    );

    await expect(getPage('abc')).resolves.toMatchObject({
      id: 'abc',
      title: 'Deck',
      kind: 'slides',
      slide_count: 3,
    });
  });
});
