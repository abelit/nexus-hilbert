import { expect, test, type Page } from '@playwright/test';

const now = '2026-12-30T02:00:00Z';

const incidents = [
  ['disaster', '核心支付集群全部不可用 — 华东双活链路断开导致订单写入全部失败并持续超过五分钟', 'pay_cluster_down'],
  ['critical', 'MySQL 主库连接数耗尽，连接超时比例 93%，影响订单与计费写入', 'mysql_connections_exhausted'],
  ['important', '订单服务 P99 延迟超过 2s 持续 10 分钟，上游调用出现排队', 'order_latency_high'],
  ['warning', '节点 node-a1 CPU 使用率持续 85%', 'node_cpu_high'],
  ['info', '证书 30 天内到期提醒', 'cert_expiring'],
  ['emergency', '历史未知等级样本（原值 emergency 保留，不降级）', 'legacy_unknown_severity'],
].map(([severity, summary, key], index) => ({
  id: index + 1,
  rule_key: key,
  rule_name: key,
  severity,
  status: 'open',
  summary,
  target_type: 'device',
  target_id: String(7 + index),
  target_name: `node-a${index + 1}`,
  event_count: index + 1,
  fired_at: now,
  last_fired_at: now,
  updated_at: now,
}));

const rules = [
  ['disaster', '核心业务全面中断（支付、订单、库存同时不可用且超过 5 分钟）', 'payment_full_outage'],
  ['critical', 'MySQL 主库不可用', 'mysql_primary_down'],
  ['important', '订单延迟升高', 'order_latency_warn'],
  ['warning', '主机 CPU 使用率超过 90%', 'cpu_high'],
  ['info', '证书即将到期', 'cert_expiry'],
].map(([severity, name, key], index) => ({
  id: index + 1,
  rule_key: key,
  kind: 'metric_raw',
  name,
  source_type: 'nexus_hilbert_builtin',
  scope_type: 'global',
  join_mode: 'all',
  severity,
  enabled: true,
  spec: { expr: 'up == 0' },
  labels: { team: 'platform' },
  created_at: now,
  updated_at: now,
}));

async function prepare(page: Page, width: number, locale: 'zh-CN' | 'en-US', theme: 'light' | 'dark') {
  await page.setViewportSize({ width, height: 900 });
  await page.addInitScript(({ locale, theme }) => {
    localStorage.setItem('nexus-hilbert-locale', locale);
    localStorage.setItem('nexus-hilbert-theme-preference', theme);
    localStorage.setItem('nexus-hilbert.auth', JSON.stringify({
      state: { token: 'e2e-token', refreshToken: 'e2e-refresh', email: 'e2e@example.com', role: 'admin' },
      version: 0,
    }));
  }, { locale, theme });
  await page.route('**/api/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    if (path === '/api/v1/me') {
      return route.fulfill({ json: { id: 1, email: 'e2e@example.com', display_name: 'Admin', phone: '', role: 'admin', status: 'active', memberships: [] } });
    }
    if (path === '/api/v1/alerts/incidents' && request.method() === 'GET') {
      const severity = url.searchParams.get('severity');
      const filtered = severity ? incidents.filter((item) => item.severity === severity) : incidents;
      const pageSize = Number(url.searchParams.get('page_size') || 20);
      return route.fulfill({ json: { items: filtered.slice(0, pageSize), total: filtered.length } });
    }
    if (path === '/api/v1/alert-rules' && request.method() === 'GET') {
      return route.fulfill({ json: { items: rules, total: rules.length } });
    }
    if (path === '/api/v1/alerts/runtime-info') {
      return route.fulfill({ json: { evaluator_interval_seconds: 30, notify_cooldown_seconds: 600 } });
    }
    return route.fulfill({ json: { items: [], total: 0 } });
  });
}

async function assertNoPageOverflow(page: Page) {
  const { docWidth, viewportWidth } = await page.evaluate(() => ({
    docWidth: document.documentElement.scrollWidth,
    viewportWidth: window.innerWidth,
  }));
  expect(docWidth, 'document must not scroll horizontally').toBeLessThanOrEqual(viewportWidth + 1);
}

for (const width of [390, 768, 1280, 1920])
  for (const locale of ['zh-CN', 'en-US'] as const)
    for (const theme of ['light', 'dark'] as const) {
      test(`five-level alert console stays readable at ${width}px ${locale} ${theme}`, async ({ page }) => {
        await prepare(page, width, locale, theme);
        const options = locale === 'zh-CN'
          ? ['全部', '灾难', '严重', '重要', '一般', '信息']
          : ['All', 'Disaster', 'Critical', 'Important', 'Warning', 'Info'];

        await page.goto('/alerts?severity=disaster');
        await expect(page.locator('main h1')).toBeVisible();
        await expect(page.locator('[data-severity="disaster"]').first()).toBeVisible();
        const filterButtons = page.getByRole('button', { name: options[1], exact: true });
        await expect(filterButtons).toBeVisible();
        const filterGroup = page.locator('div.inline-flex', { hasText: locale === 'zh-CN' ? '级别' : 'Severity' }).first();
        const filterLabel = filterGroup.locator('span').first();
        const labelBox = await filterLabel.boundingBox();
        expect(labelBox && labelBox.width).toBeGreaterThan(labelBox?.height ?? 999);
        const alertHeaderHeights = await page.locator('main table thead th').evaluateAll((ths) =>
          ths.map((th) => th.getBoundingClientRect().height));
        for (const height of alertHeaderHeights) expect(height).toBeLessThan(48);
        await assertNoPageOverflow(page);
        const alertScroll = await page.locator('main table').evaluate((table) => {
          const scroller = table.parentElement as HTMLElement;
          const canScroll = scroller.scrollWidth > scroller.clientWidth;
          scroller.scrollLeft = 120;
          return { canScroll, moved: scroller.scrollLeft > 0 };
        });
        if (width <= 390) expect(alertScroll.canScroll).toBe(true);
        if (alertScroll.canScroll) expect(alertScroll.moved).toBe(true);

        await page.goto('/alerts/rules');
        await expect(page.locator('main h1')).toBeVisible();
        await expect(page.locator('[data-severity="disaster"]').first()).toBeVisible();
        const headerLayout = await page.locator('main > header').evaluate((header) => {
          const row = header.firstElementChild as HTMLElement;
          const text = row.children[0].getBoundingClientRect();
          const actions = row.children[1].getBoundingClientRect();
          return {
            overflow: header.scrollWidth - header.clientWidth,
            textWidth: text.width,
            rowWidth: row.clientWidth,
            textBottom: text.bottom,
            actionsTop: actions.top,
          };
        });
        expect(headerLayout.overflow).toBeLessThanOrEqual(1);
        if (width < 640) {
          expect(headerLayout.textWidth).toBeGreaterThanOrEqual(headerLayout.rowWidth - 1);
          expect(headerLayout.actionsTop).toBeGreaterThanOrEqual(headerLayout.textBottom - 1);
        }
        const ruleHeaderHeights = await page.locator('main table thead th').evaluateAll((ths) =>
          ths.map((th) => th.getBoundingClientRect().height));
        for (const height of ruleHeaderHeights) expect(height).toBeLessThan(48);
        await assertNoPageOverflow(page);
        const ruleScroll = await page.locator('main table').evaluate((table) => {
          const scroller = table.parentElement as HTMLElement;
          const canScroll = scroller.scrollWidth > scroller.clientWidth;
          scroller.scrollLeft = 120;
          return { canScroll, moved: scroller.scrollLeft > 0 };
        });
        if (width <= 390) expect(ruleScroll.canScroll).toBe(true);
        if (ruleScroll.canScroll) expect(ruleScroll.moved).toBe(true);
      });
    }
