import { expect, test } from '@playwright/test';

test.use({ storageState: { cookies: [], origins: [] } });

const nodes = [
  { id: 1, model: 'biz', alias: '业务域', name: 'Commerce' },
  { id: 2, model: 'business_service', alias: '业务服务', name: 'Checkout' },
  { id: 3, model: 'application_service', alias: '应用服务', name: 'Orders' },
  { id: 4, model: 'db_cluster', alias: '数据库集群', name: 'DB-' + 'East'.repeat(20) },
];
const edges = [
  { id: 7, source: 1, target: 2, status: 'established', predicate: 'HAS_BELONGING', evidence: 'manual', upstream: true },
  { id: 8, source: 2, target: 3, status: 'pending', predicate: 'CONTAINS', evidence: 'inference', reasons: ['inference'], upstream: true },
  { id: 9, source: 3, target: 4, status: 'established', predicate: 'DEPENDS_ON', evidence: 'manual', downstream: true },
];

for (const lang of ['zh-CN', 'en-US']) {
  for (const theme of ['light', 'dark']) {
    test(`CMDB lineage ${lang} ${theme}`, async ({ page }, info) => {
      const errors: string[] = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.addInitScript(({ lang, theme }) => {
        localStorage.setItem('nexus-hilbert-locale', lang);
        localStorage.setItem('nexus-hilbert-theme-preference', theme);
        localStorage.setItem('nexus-hilbert.auth', JSON.stringify({
          state: { token: 'e2e-token', refreshToken: null, email: 'viewer@example.com', role: 'viewer' }, version: 0,
        }));
      }, { lang, theme });
      await page.route('**/api/v1/**', async (route) => {
        const path = new URL(route.request().url()).pathname;
        if (path === '/api/v1/me') return route.fulfill({ json: { id: 7, role: 'viewer', status: 'active', memberships: [] } });
        if (path.endsWith('/cmdb/ci/s')) {
          const result = [{ _id: 3, ci_id: 3, ci_type: 'application_service', name: 'Orders' }];
          return route.fulfill({ json: { result, numfound: result.length } });
        }
        if (path.endsWith('/instances/3/lineage')) return route.fulfill({ json: {
          root_id: 3, as_of: '2026-01-01T01:02:03Z', nodes, edges,
          gaps: [{ ci_id: 3, rule: 'R011', predicate: 'DEPLOYED_TO', model: 'deployment_group', incoming: false }],
        } });
        return route.fulfill({ json: { items: [], total: 0 } });
      });
      await page.goto('/cmdb/lineage');
      await page.getByRole('button', { name: /Orders/ }).click();
      const graph = page.getByTestId('lineage-graph');
      await expect(graph.locator('.react-flow__node')).toHaveCount(5);
      await expect(graph.locator('.react-flow__edge')).toHaveCount(4);
      const workspace = page.getByTestId('lineage-workspace');
      for (const width of [1280, 1920, 768, 390]) {
        await page.setViewportSize({ width, height: 950 });
        await expect.poll(() => workspace.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
        await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
        await expect(graph).toBeVisible();
        await expect(graph.getByText('Orders', { exact: true })).toBeVisible();
        await expect.poll(() => graph.evaluate((el) => {
          const box = el.getBoundingClientRect();
          return box.width > 260 && box.height >= 350 && box.x >= 0 && box.right <= innerWidth + 1;
        })).toBe(true);
        await expect.poll(() => graph.evaluate((el) => {
          const canvas = el.getBoundingClientRect();
          const root = el.querySelector('[data-id="3"]')!.getBoundingClientRect();
          return root.left >= canvas.left && root.right <= canvas.right;
        })).toBe(true);
        await page.screenshot({ path: info.outputPath(`lineage-${width}.png`) });
      }
      await workspace.getByRole('button', { name: /^(待确认|Pending)\s*1$/ }).click();
      await expect(workspace.getByText(/历史推断|Historical inference/)).toBeVisible();
      await workspace.getByRole('button', { name: /^(缺失|Missing)\s*1$/ }).click();
      await workspace.getByRole('button', { name: /R011/ }).click();
      await expect(workspace.getByText(/未查到该类有效记录|No current record/)).toBeVisible();
      expect(errors).toEqual([]);
    });
  }
}
