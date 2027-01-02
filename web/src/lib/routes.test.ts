import { describe, expect, it } from 'vitest';
import { APP_ROUTES } from './routes';

describe('APP_ROUTES', () => {
  it('exposes the presentations entry under Daily', () => {
    const route = APP_ROUTES.find((r) => r.path === '/pages?tab=slides');
    expect(route).toBeDefined();
    expect(route?.group).toBe('日常');
    expect(route?.keywords).toContain('ppt');
  });
});
