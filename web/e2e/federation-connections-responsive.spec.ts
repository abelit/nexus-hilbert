import { expect, test } from '@playwright/test';

test.use({ storageState: { cookies: [], origins: [] } });

const connection = {
  id: 1,
  kind: 'external_alert',
  name: 'nexus-morse',
  base_url: 'http://nexus-morse.cgzair-aiops.svc.cluster.local:8062',
  api_path: '/api/v1/webhook/dingtalk/database/alerts',
  method: 'GET',
  auth_type: 'bearer',
  token_set: true,
  password_set: false,
  default_days: 7,
  default_page_size: 50,
  timeout_seconds: 15,
  is_default: true,
  enabled: true,
  created_at: '2026-12-22T00:00:00Z',
  updated_at: '2026-12-22T00:00:00Z',
};

for (const theme of ['light', 'dark']) {
  test(`federation connection table stays inside its card (${theme})`, async ({ page }, info) => {
    await page.addInitScript((theme) => {
      localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
      localStorage.setItem('nexus-hilbert.theme-preference', theme);
      localStorage.setItem(
        'nexus-hilbert.auth',
        JSON.stringify({
          state: { token: 'e2e-token', refreshToken: null, role: 'admin', email: 'e2e@example.com' },
          version: 0,
        }),
      );
    }, theme);
    await page.route('**/api/v1/**', async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/federation/connections')) {
        await route.fulfill({ json: { items: [connection], total: 1 } });
        return;
      }
      if (path.endsWith('/federation/connections/health')) {
        await route.fulfill({ json: { items: [{ id: 1, name: 'nexus-morse', ok: true }], total: 1 } });
        return;
      }
      await route.fulfill({ json: { items: [], total: 0 } });
    });

    await page.setViewportSize({ width: 1024, height: 900 });
    await page.goto('/settings/federation');
    await expect(page.getByRole('cell', { name: 'nexus-morse', exact: true })).toBeVisible();

    for (const width of [390, 768, 1024, 1280, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      const layout = await page.evaluate(() => {
        const table = document.querySelector('.og-resource-table') as HTMLElement | null;
        if (!table) return null;
        const card = table.closest('[data-slot="card"], .og-card') as HTMLElement | null;
        const tableBox = table.getBoundingClientRect();
        const cardBox = (card ?? table.parentElement)!.getBoundingClientRect();
        const actions = table.querySelector('tbody tr td:last-child') as HTMLElement | null;
        return {
          pageOverflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          tableRight: tableBox.right,
          cardRight: cardBox.right,
          tableScrollWidth: table.scrollWidth,
          tableClientWidth: table.clientWidth,
          actionsRight: actions?.getBoundingClientRect().right ?? 0,
        };
      });
      expect(layout).not.toBeNull();
      expect(layout!.pageOverflow).toBeLessThanOrEqual(1);
      expect(layout!.tableRight).toBeLessThanOrEqual(layout!.cardRight + 1);
      // Scroll the table container to the far right and verify actions stay reachable.
      const actionsVisible = await page.evaluate(() => {
        const table = document.querySelector('.og-resource-table') as HTMLElement | null;
        if (!table) return false;
        table.scrollLeft = table.scrollWidth;
        const actions = table.querySelector('tbody tr td:last-child') as HTMLElement | null;
        if (!actions) return false;
        const box = table.getBoundingClientRect();
        const actionBox = actions.getBoundingClientRect();
        return actionBox.right <= box.right + 1 && actionBox.left >= box.left - 1;
      });
      expect(actionsVisible).toBe(true);
      await page.screenshot({ path: info.outputPath(`federation-${theme}-${width}.png`), fullPage: true });
    }
  });
}


const displayColumns = [
  { key: 'severity', kind: 'builtin', path: 'alert.labels.severity', render: 'badge', visible: true, position: 0 },
  { key: 'host', kind: 'custom', path: 'alert.labels.host', render: 'text', label_zh: '主机', label_en: 'Host', visible: true, position: 1 },
  {
    key: 'alert_default_selectfield_mdqphoxc053a12bd',
    kind: 'custom',
    path: 'notify_data.yida_flow_bindings.default.data.selectField_mdqphoxc',
    render: 'text',
    label_zh: '告警状态',
    label_en: 'Alert status',
    visible: true,
    position: 2,
  },
];

for (const theme of ['light', 'dark']) {
  test(`display columns table stays inside its card (${theme})`, async ({ page }, info) => {
    await page.addInitScript((theme) => {
      localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
      localStorage.setItem('nexus-hilbert.theme-preference', theme);
      localStorage.setItem(
        'nexus-hilbert.auth',
        JSON.stringify({
          state: { token: 'e2e-token', refreshToken: null, role: 'admin', email: 'e2e@example.com' },
          version: 0,
        }),
      );
    }, theme);
    await page.route('**/api/v1/**', async (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/federation/columns')) {
        await route.fulfill({ json: { items: displayColumns, total: displayColumns.length } });
        return;
      }
      await route.fulfill({ json: { items: [], total: 0 } });
    });

    await page.setViewportSize({ width: 1024, height: 900 });
    await page.goto('/settings/federation');
    await expect(page.getByRole('heading', { name: '展示列' })).toBeVisible();

    for (const width of [390, 768, 1024, 1280, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      const layout = await page.evaluate(() => {
        const table = document.querySelector('.og-resource-table') as HTMLElement | null;
        if (!table) return null;
        const card = table.closest('.og-card') as HTMLElement | null;
        const tableBox = table.getBoundingClientRect();
        const cardBox = (card ?? table.parentElement)!.getBoundingClientRect();
        return {
          pageOverflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          tableRight: tableBox.right,
          cardRight: cardBox.right,
        };
      });
      expect(layout).not.toBeNull();
      expect(layout!.pageOverflow).toBeLessThanOrEqual(1);
      expect(layout!.tableRight).toBeLessThanOrEqual(layout!.cardRight + 1);
      const actionsVisible = await page.evaluate(() => {
        const table = document.querySelector('.og-resource-table') as HTMLElement | null;
        if (!table) return false;
        table.scrollLeft = table.scrollWidth;
        const actions = table.querySelector('tbody tr td:last-child') as HTMLElement | null;
        if (!actions) return false;
        const box = table.getBoundingClientRect();
        const actionBox = actions.getBoundingClientRect();
        return actionBox.right <= box.right + 1 && actionBox.left >= box.left - 1;
      });
      expect(actionsVisible).toBe(true);
      await page.screenshot({ path: info.outputPath(`federation-columns-${theme}-${width}.png`), fullPage: true });
    }
  });
}
