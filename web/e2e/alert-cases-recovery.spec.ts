import { mkdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import { expect, test, type Page } from '@playwright/test';

const now = '2026-12-31T06:00:00Z';
const caseSummary = {
  id: 9,
  scope: 'active:default',
  status: 'observing',
  priority: 'P2',
  peak_priority: 'P2',
  priority_pending_review: false,
  investigation_strategy: 'case',
  anchor: 'device:42',
  fault_family: 'disk',
  max_active_severity: 'critical',
  peak_severity: 'critical',
  member_count: 2,
  owner_user_id: 7,
  started_at: '2026-12-31T05:50:00Z',
  first_member_at: '2026-12-31T05:50:00Z',
  last_changed_at: now,
  recovered_at: '2026-12-31T05:58:00Z',
  closed_at: null,
  row_version: 4,
};

const caseDetail = {
  case: caseSummary,
  members: [
    {
      episode_id: 101,
      rule_name: 'DeviceDiskHigh',
      display_name: 'Host disk usage high',
      severity: 'critical',
      state: 'resolved',
      start_sec: 1798696200,
      start_nsec: 0,
      observed_count: 5,
      last_observed_at: now,
    },
    {
      episode_id: 102,
      rule_name: 'ServiceLatencyHigh',
      display_name: 'Order API latency high',
      severity: 'important',
      state: 'resolved',
      start_sec: 1798696260,
      start_nsec: 0,
      observed_count: 3,
      last_observed_at: now,
    },
  ],
  events: [
    {
      id: 1,
      case_id: 9,
      seq: 1,
      event_type: 'created',
      actor_type: 'system',
      payload: { reason: 'aggregated' },
      occurred_at: '2026-12-31T05:50:10Z',
    },
    {
      id: 2,
      case_id: 9,
      seq: 2,
      event_type: 'recovery_verified',
      actor_type: 'system',
      payload: { policy_version: 'm5-recovery-v1' },
      occurred_at: now,
    },
  ],
  resources: [
    {
      episode_id: 101,
      role: 'target',
      revision: 'v1',
      status: 'matched',
      entity_type: 'device',
      source_system: 'manager',
      source_id: 'fp-demo',
      ci_id: 42,
      canonical_key: 'device:42',
      policy_version: 'm2-resource-v1',
    },
  ],
  priority_assessments: [
    {
      id: 1,
      case_id: 9,
      case_version: 4,
      policy_version: 'm3-priority-v1',
      evidence_state: 'valid',
      matched_rule: 'rule_3_important_degradation_or_redundancy_loss',
      suggested_priority: 'P2',
      applied_priority: 'P2',
      pending_review: false,
      manual_override: false,
      reason: '关键冗余丧失，业务探测通过',
      occurred_at: now,
    },
  ],
};

const reports = [
  {
    id: 3,
    case_id: 9,
    analysis_version: 1,
    run_no: 1,
    case_version: 4,
    kind: 'ai_case',
    trigger: 'manual',
    status: 'ready',
    summary: '故障事件 #9：2 个成员，优先级 P2',
    root_cause: '磁盘空间耗尽导致本地写入阻塞',
    findings_md: '## 已观测事实\n- host disk usage 96%\n- write latency increased\n\n## 证据缺口\n- 未采集完整文件系统增长历史',
    affected_window: '2026-12-31T05:50:00Z/2026-12-31T06:00:00Z',
    evidence_check: {
      version: 1,
      status: 'partial',
      issues: ['ai_output_requires_manual_verification'],
      root_cause: { source_ids: ['E1'], status: 'partial', issues: [] },
      sources: [
        {
          id: 'E1',
          tool_call_id: 'call-1',
          session_id: 'sess-case',
          tool: 'query_promql',
          state: 'available',
          target: 'device_id=42',
          started_at: now,
          data_start: '2026-12-31T05:40:00Z',
          data_end: now,
        },
        {
          id: 'E2',
          tool_call_id: 'call-2',
          session_id: 'sess-case',
          tool: 'query_logql',
          state: 'timeout',
          target: 'device_id=42',
          started_at: now,
        },
      ],
    },
    tool_call_count: 2,
    created_at: now,
    ready_at: now,
  },
];

const recoveryChecks = [
  {
    id: 1,
    case_id: 9,
    check_type: 'availability_probe',
    target: 'device:42',
    status: 'passed',
    source: 'prometheus_probe',
    policy_version: 'm5-recovery-v1',
    summary: 'prometheus_availability_healthy',
    observed_at: now,
    created_at: now,
  },
  {
    id: 2,
    case_id: 9,
    check_type: 'critical_transaction',
    target: 'checkout-pay',
    status: 'passed',
    source: 'txn_probe',
    policy_version: 'm5-recovery-v1',
    summary: 'payment success rate 99.6%',
    observed_at: now,
    created_at: now,
  },
];

const feedbacks = [
  {
    id: 1,
    case_id: 9,
    report_id: 3,
    feedback: 'partial',
    reason: '根因部分确认，仍需检查磁盘增长来源',
    actor_id: 7,
    created_at: now,
  },
];

const policies = [
  {
    id: 1,
    domain_id: 'default',
    service_key: 'device:42',
    policy_version: 'm5-recovery-v1',
    require_availability_probe: true,
    require_critical_transaction: true,
    max_error_rate: 0.05,
    max_latency_ms: 800,
    availability_query: 'min(up{service="orders"})',
    availability_min_value: 1,
    error_rate_query: 'sum(rate(errors[5m]))',
    latency_query: 'histogram_quantile(0.95, sum(rate(latency_bucket[5m])) by (le))',
    window_seconds: 600,
    enabled: true,
    updated_at: now,
  },
];

async function prepare(page: Page, width: number, locale: 'zh-CN' | 'en-US', theme: 'light' | 'dark') {
  await page.setViewportSize({ width, height: 900 });
  await page.addInitScript(({ locale, theme }) => {
    localStorage.setItem('nexus-hilbert-locale', locale);
    localStorage.setItem('nexus-hilbert-theme-preference', theme);
    localStorage.setItem(
      'nexus-hilbert.auth',
      JSON.stringify({
        state: { token: 'e2e-token', refreshToken: 'e2e-refresh', email: 'e2e@example.com', role: 'admin' },
        version: 0,
      }),
    );
  }, { locale, theme });
  await page.route('**/api/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    const method = request.method();
    if (path === '/api/v1/me') {
      return route.fulfill({
        json: { id: 1, email: 'e2e@example.com', display_name: 'Admin', phone: '', role: 'admin', status: 'active', memberships: [] },
      });
    }
    if (path === '/api/v1/alert-cases' && method === 'GET') {
      return route.fulfill({ json: { items: [caseSummary], total: 1, page: 1, page_size: 30 } });
    }
    if (path === '/api/v1/alert-cases/recovery-policies' && method === 'GET') {
      return route.fulfill({ json: { items: policies, total: policies.length } });
    }
    if (path === '/api/v1/alert-cases/9' && method === 'GET') {
      return route.fulfill({ json: caseDetail });
    }
    if (path === '/api/v1/alert-cases/9/reports' && method === 'GET') {
      return route.fulfill({ json: { items: reports, total: reports.length } });
    }
    if (path === '/api/v1/alert-cases/9/recovery-checks' && method === 'GET') {
      return route.fulfill({ json: { items: recoveryChecks, total: recoveryChecks.length } });
    }
    if (path === '/api/v1/alert-cases/9/recovery-checks' && method === 'POST') {
      return route.fulfill({ status: 201, json: recoveryChecks[0] });
    }
    if (path === '/api/v1/alert-cases/9/feedback' && method === 'GET') {
      return route.fulfill({ json: { items: feedbacks, total: feedbacks.length } });
    }
    if (path === '/api/v1/alert-cases/9/feedback' && method === 'POST') {
      return route.fulfill({ status: 201, json: feedbacks[0] });
    }
    if (path === '/api/v1/alert-cases/9/postmortem') {
      return route.fulfill({ status: 404, json: { error: 'not found' } });
    }
    if (path === '/api/v1/alert-cases/9/reports/3/evidence/E1') {
      return route.fulfill({
        json: {
          source: reports[0].evidence_check.sources[0],
          arguments: '{"expr":"disk_used_percent"}',
          result: '{"value":96.4}',
          truncated: false,
        },
      });
    }
    return route.fulfill({ json: { items: [], total: 0 } });
  });
}

async function openCase(page: Page, locale: 'zh-CN' | 'en-US') {
  await page.goto('/alerts?source=cases');
  await expect(page.locator('main h1')).toBeVisible();
  await expect(page.getByText('device:42').first()).toBeVisible();
  await page.getByText('device:42').first().click();
  const title = locale === 'zh-CN' ? '故障事件 #9' : 'Fault case #9';
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('dialog')).toContainText(title);
  await expect(page.getByRole('dialog')).toContainText(locale === 'zh-CN' ? '恢复验证' : 'Recovery verification');
  await expect(page.getByTestId('case-report-evidence')).toBeVisible();
}

async function assertNoHorizontalOverflow(page: Page) {
  const dimensions = await page.evaluate(() => ({
    doc: document.documentElement.scrollWidth,
    viewport: window.innerWidth,
    dialog: document.querySelector('[role="dialog"]')?.scrollWidth ?? 0,
    dialogClient: document.querySelector('[role="dialog"]')?.clientWidth ?? 0,
  }));
  expect(dimensions.doc, 'document width').toBeLessThanOrEqual(dimensions.viewport + 1);
  if (dimensions.dialog > 0) {
    expect(dimensions.dialog, 'dialog width').toBeLessThanOrEqual(dimensions.dialogClient + 1);
  }
}

test('captures real browser screenshots for recovery, feedback and policy UI', async ({ page }) => {
  const dir = resolve(process.cwd(), '../output/playwright/alert-cases');
  await mkdir(dir, { recursive: true });
  for (const theme of ['light', 'dark'] as const) {
    await prepare(page, 1280, 'zh-CN', theme);
    await openCase(page, 'zh-CN');
    const htmlClass = await page.evaluate(() => document.documentElement.className);
    expect(htmlClass).toContain(theme === 'light' ? 'theme-light' : 'theme-dark');

    // Capture the recovery verification section with checks and manual entry form.
    await page.getByRole('dialog').getByText(/恢复验证/).first().scrollIntoViewIfNeeded();
    await expect(page.getByRole('dialog')).toContainText('availability_probe');
    await expect(page.getByRole('dialog')).toContainText('critical_transaction');
    await page.screenshot({ path: resolve(dir, `case-recovery-1280-zh-${theme}.png`) });

    // Open the per-report feedback editor to capture the new controls.
    await page.getByRole('button', { name: '反馈', exact: true }).click();
    await page.getByPlaceholder('反馈理由').fill('已核对恢复探测与关键交易结果');
    await expect(page.getByRole('button', { name: '提交反馈' })).toBeVisible();
    await page.screenshot({ path: resolve(dir, `case-recovery-feedback-1280-zh-${theme}.png`) });
    await assertNoHorizontalOverflow(page);

    // Expand the raw evidence viewer.
    await page.getByRole('button', { name: '查看查询与结果' }).first().click();
    await expect(page.getByText(/"value": 96.4/)).toBeVisible();
    await page.screenshot({ path: resolve(dir, `case-evidence-1280-zh-${theme}.png`) });

    // Close case modal, open admin policy manager from the page header.
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: '恢复策略' }).click();
    await expect(page.getByRole('dialog')).toContainText('恢复验证策略');
    await page.getByRole('dialog').getByRole('button', { name: 'device:42', exact: true }).click();
    expect(await page.locator('label:has-text("服务键") input').inputValue()).toBe('device:42');
    expect(await page.locator('textarea').first().inputValue()).toBe('min(up{service="orders"})');
    await page.screenshot({ path: resolve(dir, `recovery-policy-1280-zh-${theme}.png`) });
    await assertNoHorizontalOverflow(page);
    await page.keyboard.press('Escape');
  }
});

for (const width of [390, 768, 1280, 1920]) {
  for (const locale of ['zh-CN', 'en-US'] as const) {
    for (const theme of ['light', 'dark'] as const) {
      test(`recovery UI stays contained at ${width}px ${locale} ${theme}`, async ({ page }) => {
        await prepare(page, width, locale, theme);
        await openCase(page, locale);
        await assertNoHorizontalOverflow(page);
        await page.getByRole('button', { name: locale === 'zh-CN' ? '查看查询与结果' : 'View query and result' }).first().click();
        await assertNoHorizontalOverflow(page);
        await page.keyboard.press('Escape');
        await page.getByRole('button', { name: locale === 'zh-CN' ? '恢复策略' : 'Recovery policies' }).click();
        const dialog = page.getByRole('dialog');
        await expect(dialog).toBeVisible();
        await expect(dialog).toContainText(locale === 'zh-CN' ? '恢复验证策略' : 'Recovery verification policies');
        await assertNoHorizontalOverflow(page);
      });
    }
  }
}
