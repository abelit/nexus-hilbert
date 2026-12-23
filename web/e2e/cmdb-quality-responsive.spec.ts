import { expect, test, type Page } from '@playwright/test';

// Responsive and interaction coverage for the CMDB data-quality dashboard.
//
// THE API IS MOCKED. The real endpoints need a database and a populated
// estate; the mocks carry realistic coverage, findings and snapshot history so
// the screenshot suite exercises the populated layout rather than only empty
// states. Empty, permission and failure states get their own tests.

test.use({ storageState: { cookies: [], origins: [] } });

const REPORT = {
  generated_at: '2026-12-24T10:00:00Z',
  models: 18,
  instances: 342,
  relations: 1280,
  hosts: { total: 120, with_value: 112, missing: 8, values: { physical_server: 70, virtual_machine: 42 } },
  platforms: { total: 7, with_value: 7, missing: 0, values: { public_cloud: 3, virtualization: 4 } },
  clusters: { total: 9, with_value: 8, missing: 1, values: { kubernetes: 5, vmware: 4 } },
  service_instances: { total: 210, with_host: 188, missing_host: 22 },
  governance: {
    'host.environment': { total: 120, with_value: 114, missing: 6 },
    'host.owner_team': { total: 120, with_value: 96, missing: 24 },
    'host.criticality': { total: 120, with_value: 108, missing: 12 },
    'host.lifecycle_status': { total: 120, with_value: 120, missing: 0 },
    'service_instance.lifecycle_status': { total: 210, with_value: 196, missing: 14 },
  },
  relation_quality: {
    total: 1280,
    by_type: { RUNS_ON: 640, DEPLOYED_TO: 320, CALLS: 320 },
    orphan_endpoints: 4,
    orphan_relation_type: 1,
    self_loops: 2,
    missing_evidence: 86,
    legacy_evidence: 12,
    missing_observed_at: 144,
  },
  identity: {
    total: 460,
    by_state: { active: 448, stale: 8, retired: 4 },
    stale: 8,
    projection_outcomes: { applied: 450, skipped: 10 },
  },
  lifecycle: { 'service_instance.total': 210, 'service_instance.missing': 14 },
};

const EMPTY_REPORT = {
  ...REPORT,
  models: 0,
  instances: 0,
  relations: 0,
  hosts: { total: 0, with_value: 0, missing: 0 },
  platforms: { total: 0, with_value: 0, missing: 0 },
  clusters: { total: 0, with_value: 0, missing: 0 },
  service_instances: { total: 0, with_host: 0, missing_host: 0 },
  governance: {},
  relation_quality: {
    total: 0, orphan_endpoints: 0, orphan_relation_type: 0, self_loops: 0,
    missing_evidence: 0, legacy_evidence: 0, missing_observed_at: 0,
  },
  identity: { total: 0, stale: 0 },
  lifecycle: {},
};

const THRESHOLDS = {
  max_host_missing_ratio: 0.1,
  max_platform_missing_ratio: 0.1,
  max_cluster_missing_ratio: 0.1,
  max_governance_missing_ratio: 0.2,
  max_service_instance_host_missing_ratio: 0.2,
  max_relation_orphan_ratio: 0.01,
  max_relation_missing_evidence_ratio: 0.5,
  max_identity_stale_ratio: 0.1,
  max_lifecycle_missing_ratio: 0.2,
};

const FINDINGS = {
  generated_at: '2026-12-24T10:00:00Z',
  thresholds: THRESHOLDS,
  findings: [
    {
      code: 'host_classification_missing',
      severity: 'warning',
      metric: 'host_kind',
      observed: 0.0667,
      threshold: 0.1,
      message: 'host host_kind missing',
    },
    {
      code: 'relation_orphan',
      severity: 'critical',
      metric: 'relations',
      observed: 0.0039,
      threshold: 0.01,
      message: 'relations with orphan endpoint/type',
    },
    {
      code: 'relation_missing_evidence',
      severity: 'warning',
      metric: 'relations',
      observed: 0.0672,
      threshold: 0.5,
      message: 'relations missing evidence_source',
    },
    {
      code: 'governance_missing',
      severity: 'warning',
      metric: 'governance',
      subject: 'host.owner_team_with_a_very_long_subject_name_for_truncation_check',
      observed: 0.2,
      threshold: 0.2,
      message: 'host.owner_team missing',
    },
  ],
  total: 4,
};

const OLDER_REPORT = {
  ...REPORT,
  generated_at: '2026-12-23T10:00:00Z',
  hosts: { ...REPORT.hosts, with_value: 100, missing: 20 },
  platforms: { ...REPORT.platforms, with_value: 6, missing: 1 },
  clusters: { ...REPORT.clusters, with_value: 7, missing: 2 },
  service_instances: { ...REPORT.service_instances, with_host: 170, missing_host: 40 },
};

const OLDEST_REPORT = {
  ...REPORT,
  generated_at: '2026-12-22T10:00:00Z',
  hosts: { ...REPORT.hosts, with_value: 90, missing: 30 },
  platforms: { ...REPORT.platforms, with_value: 5, missing: 2 },
  clusters: { ...REPORT.clusters, with_value: 6, missing: 3 },
  service_instances: { ...REPORT.service_instances, with_host: 150, missing_host: 60 },
};

const HISTORY = [
  { id: 3, created_at: '2026-12-24T10:00:00Z', report: REPORT },
  { id: 2, created_at: '2026-12-23T10:00:00Z', report: OLDER_REPORT },
  { id: 1, created_at: '2026-12-22T10:00:00Z', report: OLDEST_REPORT },
];

type MockOptions = {
  report?: typeof REPORT;
  findings?: typeof FINDINGS;
  history?: typeof HISTORY;
  role?: 'admin' | 'viewer';
  shouldFailFindings?: () => boolean;
};

async function initSession(page: Page, locale: string, theme: string, role: 'admin' | 'viewer') {
  await page.addInitScript(({ locale, theme, role }) => {
    localStorage.setItem('nexus-hilbert-locale', locale);
    localStorage.setItem('nexus-hilbert-theme-preference', theme);
    localStorage.setItem('nexus-hilbert.auth', JSON.stringify({
      state: {
        token: 'e2e-token',
        refreshToken: null,
        email: 'e2e@example.com',
        role,
      },
      version: 0,
    }));
  }, { locale, theme, role });
}

async function mockQualityAPI(page: Page, options: MockOptions = {}) {
  const report = options.report ?? REPORT;
  const findings = options.findings ?? FINDINGS;
  const role = options.role ?? 'admin';
  let history = [...(options.history ?? HISTORY)];

  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();

    if (path === '/api/v1/me') {
      await route.fulfill({
        json: {
          id: 7,
          email: 'e2e@example.com',
          display_name: 'E2E Admin',
          phone: '',
          role,
          status: 'active',
          memberships: [],
        },
      });
      return;
    }
    if (path === '/api/v1/cmdb/quality') {
      await route.fulfill({ json: report });
      return;
    }
    if (path === '/api/v1/cmdb/quality/history') {
      await route.fulfill({ json: { items: history, total: history.length } });
      return;
    }
    if (path === '/api/v1/cmdb/quality/findings') {
      if (options.shouldFailFindings?.()) {
        await route.fulfill({ status: 503, body: 'quality findings unavailable' });
        return;
      }
      await route.fulfill({ json: findings });
      return;
    }
    if (path === '/api/v1/cmdb/quality/snapshots' && method === 'POST') {
      const next = { id: 100 + history.length, created_at: '2026-12-24T10:05:00Z', report };
      history = [next, ...history];
      await route.fulfill({ json: next });
      return;
    }
    if (path === '/api/v1/system-settings') {
      await route.fulfill({ json: { items: [], total: 0 } });
      return;
    }
    if (path === '/api/v1/alerts/incidents') {
      await route.fulfill({ json: { items: [], total: 0 } });
      return;
    }
    await route.fulfill({ json: { items: [], total: 0 } });
  });
}

const WIDTHS = [390, 768, 1280, 1920];
const THEMES = ['light', 'dark'] as const;
const LOCALES = ['zh-CN', 'en-US'] as const;

for (const width of WIDTHS) {
  for (const theme of THEMES) {
    for (const locale of LOCALES) {
      test(`quality dashboard ${width}px ${theme} ${locale}`, async ({ page }, testInfo) => {
        await page.setViewportSize({ width, height: 900 });
        await initSession(page, locale, theme, 'admin');
        await mockQualityAPI(page);

        await page.goto('/cmdb/quality');
        await expect(page.getByRole('heading', {
          name: locale === 'en-US' ? 'Data quality' : '数据质量',
        })).toBeVisible();
        await expect(page.locator('html')).toHaveClass(theme === 'light' ? /\blight\b/ : /\bdark\b/);
        await expect(page.getByText(locale === 'en-US' ? 'Host kind missing' : '主机类型缺失')).toBeVisible();
        await expect(page.locator('.recharts-wrapper')).toBeVisible();

        const layout = await page.evaluate(() => {
          const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
          const cards = Array.from(document.querySelectorAll('section')).map((node) => {
            const box = node.getBoundingClientRect();
            return { left: box.left, right: box.right };
          });
          const scroller = document.querySelector('.cmdb-table .overflow-x-auto') as HTMLElement | null;
          const findingsScroll = scroller
            ? scroller.scrollWidth - scroller.clientWidth
            : 0;
          return { overflow, cards, findingsScroll };
        });
        expect(layout.overflow).toBeLessThanOrEqual(1);
        expect(layout.cards.every((card) => card.left >= -1 && card.right <= width + 1)).toBe(true);

        // The findings table may scroll inside its own container on narrow
        // screens, but it must stay inside the page rather than widening it.
        if (width === 390) {
          expect(layout.findingsScroll).toBeGreaterThan(0);
          const scroller = page.locator('.cmdb-table .overflow-x-auto');
          await scroller.evaluate((node) => { node.scrollLeft = node.scrollWidth; });
          await expect(page.getByRole('columnheader', {
            name: locale === 'en-US' ? 'Observed / threshold' : '观测 / 阈值',
          })).toBeVisible();
        }

        await page.screenshot({
          path: testInfo.outputPath(`quality-${width}-${theme}-${locale}-top.png`),
        });

        // The layout scrolls inside the page shell, so capture the lower
        // sections after scrolling them into view instead of relying on
        // fullPage (which cannot see an inner scroll container).
        await page.getByRole('heading', {
          name: locale === 'en-US' ? 'Quality trend' : '质量趋势',
        }).scrollIntoViewIfNeeded();
        await page.waitForTimeout(150);
        await page.screenshot({
          path: testInfo.outputPath(`quality-${width}-${theme}-${locale}-lower.png`),
        });

        await page.getByRole('heading', {
          name: locale === 'en-US' ? 'Relation and identity integrity' : '关系与身份完整性',
        }).scrollIntoViewIfNeeded();
        await page.waitForTimeout(150);
        await page.screenshot({
          path: testInfo.outputPath(`quality-${width}-${theme}-${locale}-bottom.png`),
        });
      });
    }
  }
}

test('admin records a snapshot from the quality dashboard', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await initSession(page, 'zh-CN', 'light', 'admin');
  await mockQualityAPI(page);
  await page.goto('/cmdb/quality');
  await expect(page.getByText('最近 3 次快照')).toBeVisible();

  await page.getByRole('button', { name: '记录快照' }).click();
  await expect(page.getByText('最近 4 次快照')).toBeVisible();
  await expect(page.getByText('已记录质量快照')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('quality-record-snapshot-1280.png') });
});

test('viewer sees the empty-inventory guidance without snapshot actions', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await initSession(page, 'zh-CN', 'light', 'viewer');
  await mockQualityAPI(page, {
    report: EMPTY_REPORT,
    findings: { generated_at: '2026-12-24T10:00:00Z', thresholds: THRESHOLDS, findings: [], total: 0 },
    history: [],
    role: 'viewer',
  });
  await page.goto('/cmdb/quality');
  await expect(page.getByText('暂无 CMDB 资源数据')).toBeVisible();
  await expect(page.getByText('还没有质量快照')).toBeVisible();
  await expect(page.getByRole('button', { name: '记录快照' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: '查看资源数据' })).toBeVisible();
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(1);
  await page.getByText('暂无 CMDB 资源数据').scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('quality-empty-viewer-390.png') });
});

test('findings failure shows a retryable error and recovers', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 768, height: 900 });
  await initSession(page, 'zh-CN', 'dark', 'admin');
  let allowFindings = false;
  await mockQualityAPI(page, { shouldFailFindings: () => !allowFindings });
  await page.goto('/cmdb/quality');
  const alert = page.getByRole('alert').filter({ hasText: 'quality findings unavailable' });
  await expect(alert).toBeVisible();
  await page.getByRole('heading', { name: '阈值发现' }).scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('quality-findings-error-768-dark.png') });

  allowFindings = true;
  await alert.getByRole('button', { name: '重试' }).click();
  await expect(page.getByText('主机类型缺失')).toBeVisible();
  await expect(alert).toHaveCount(0);
});
