import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { server } from '@/test/msw-server';
import { useAuth } from '@/store/auth';
import QualityPage from './Quality';
import { ToastProvider } from '../components/Toast';
import type { QualityFindingsReport, QualityReport, QualitySnapshotView } from '../api/quality';

vi.setConfig({ testTimeout: 15000 });

vi.mock('recharts', () => ({
  ResponsiveContainer: () => null,
  LineChart: () => null,
  Line: () => null,
  CartesianGrid: () => null,
  Tooltip: () => null,
  XAxis: () => null,
  YAxis: () => null,
}));

const report: QualityReport = {
  generated_at: '2026-12-24T10:00:00Z',
  models: 8,
  instances: 12,
  relations: 20,
  hosts: { total: 4, with_value: 3, missing: 1 },
  platforms: { total: 4, with_value: 4, missing: 0 },
  clusters: { total: 2, with_value: 2, missing: 0 },
  service_instances: { total: 2, with_host: 1, missing_host: 1 },
  governance: {
    'host.environment': { total: 4, with_value: 3, missing: 1 },
    'host.owner_team': { total: 4, with_value: 2, missing: 2 },
  },
  relation_quality: {
    total: 20,
    orphan_endpoints: 1,
    orphan_relation_type: 0,
    self_loops: 2,
    missing_evidence: 3,
    legacy_evidence: 1,
    missing_observed_at: 4,
  },
  identity: { total: 5, stale: 1 },
  lifecycle: { 'service_instance.total': 2, 'service_instance.missing': 1 },
};

const emptyReport: QualityReport = {
  ...report,
  models: 0,
  instances: 0,
  relations: 0,
  hosts: { total: 0, with_value: 0, missing: 0 },
  platforms: { total: 0, with_value: 0, missing: 0 },
  clusters: { total: 0, with_value: 0, missing: 0 },
  service_instances: { total: 0, with_host: 0, missing_host: 0 },
  governance: {},
  relation_quality: {
    total: 0,
    orphan_endpoints: 0,
    orphan_relation_type: 0,
    self_loops: 0,
    missing_evidence: 0,
    legacy_evidence: 0,
    missing_observed_at: 0,
  },
  identity: { total: 0, stale: 0 },
  lifecycle: {},
};

const thresholds = {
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

const findingsReport: QualityFindingsReport = {
  generated_at: '2026-12-24T10:00:00Z',
  thresholds,
  findings: [
    {
      code: 'host_classification_missing',
      severity: 'warning',
      metric: 'host_kind',
      observed: 0.25,
      threshold: 0.1,
      message: 'host host_kind missing: 1 of 4 missing (25.0% > 10.0%)',
    },
    {
      code: 'relation_orphan',
      severity: 'critical',
      metric: 'relations',
      observed: 0.05,
      threshold: 0.01,
      message: 'relations with orphan endpoint/type: 1 of 20 missing (5.0% > 1.0%)',
    },
  ],
  total: 2,
};

const emptyFindings: QualityFindingsReport = {
  ...findingsReport,
  findings: [],
  total: 0,
};

const olderReport: QualityReport = {
  ...report,
  generated_at: '2026-12-23T10:00:00Z',
  hosts: { total: 4, with_value: 2, missing: 2 },
};

const history: QualitySnapshotView[] = [
  { id: 2, created_at: '2026-12-24T10:00:00Z', report },
  { id: 1, created_at: '2026-12-23T10:00:00Z', report: olderReport },
];

function mockQuality(options: {
  report?: QualityReport;
  findings?: QualityFindingsReport;
  history?: QualitySnapshotView[];
} = {}) {
  const currentHistory = options.history ?? history;
  server.use(
    http.get('/api/v1/cmdb/quality', () => HttpResponse.json(options.report ?? report)),
    http.get('/api/v1/cmdb/quality/findings', () => HttpResponse.json(options.findings ?? findingsReport)),
    http.get('/api/v1/cmdb/quality/history', () =>
      HttpResponse.json({ items: currentHistory, total: currentHistory.length }),
    ),
  );
}

function renderPage() {
  return render(
    <MemoryRouter>
      <ToastProvider>
        <QualityPage />
      </ToastProvider>
    </MemoryRouter>,
  );
}

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAuth.setState({ token: null, role: 'admin' });
});

describe('CMDB data quality page', () => {
  it('renders overview coverage, findings, trend and integrity sections', async () => {
    mockQuality();
    renderPage();

    expect(await screen.findByRole('heading', { name: '数据质量' })).toBeInTheDocument();
    expect(await screen.findByRole('heading', { name: '当前概览' })).toBeInTheDocument();
    expect(screen.getAllByText('75%').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('50%').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('100%').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('模型')).toBeInTheDocument();
    expect(screen.getByText('8')).toBeInTheDocument();

    expect(await screen.findByText('主机类型缺失')).toBeInTheDocument();
    expect(screen.getByText('孤儿关系')).toBeInTheDocument();
    expect(screen.getByText('严重')).toBeInTheDocument();
    expect(screen.getByText('警告')).toBeInTheDocument();
    expect(screen.getByText('25% / 10%')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '级别' })).toBeInTheDocument();

    expect(screen.getByRole('heading', { name: '质量趋势' })).toBeInTheDocument();
    expect(screen.getByText('最近 2 次快照')).toBeInTheDocument();
    expect(screen.getByText('质量趋势数据')).toBeInTheDocument();
    // The chart wrapper is replaced by a mock in jsdom; the accessible data
    // table still carries the snapshot values.
    expect(screen.getAllByText('主机类型').length).toBeGreaterThan(0);

    expect(screen.getByRole('heading', { name: '治理字段覆盖' })).toBeInTheDocument();
    expect(screen.getByText('主机环境')).toBeInTheDocument();
    expect(screen.getByText('2 / 4')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '关系与身份完整性' })).toBeInTheDocument();
    expect(screen.getByText('孤儿端点')).toBeInTheDocument();
    expect(screen.getByText('过期外部身份')).toBeInTheDocument();
  });

  it('lets an admin record a snapshot and refreshes the history', async () => {
    let posted = 0;
    let current = [...history];
    const saved: QualitySnapshotView = {
      id: 3,
      created_at: '2026-12-24T10:05:00Z',
      report,
    };
    server.use(
      http.get('/api/v1/cmdb/quality', () => HttpResponse.json(report)),
      http.get('/api/v1/cmdb/quality/findings', () => HttpResponse.json(findingsReport)),
      http.get('/api/v1/cmdb/quality/history', () =>
        HttpResponse.json({ items: current, total: current.length }),
      ),
      http.post('/api/v1/cmdb/quality/snapshots', () => {
        posted += 1;
        current = [saved, ...current];
        return HttpResponse.json(saved);
      }),
    );
    renderPage();

    await screen.findByText('最近 2 次快照');
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: '记录快照' }));

    await waitFor(() => expect(posted).toBe(1));
    expect(await screen.findByText('最近 3 次快照')).toBeInTheDocument();
    expect(await screen.findByText('已记录质量快照')).toBeInTheDocument();
  });

  it('hides the snapshot action for viewers and explains who can record', async () => {
    useAuth.setState({ token: null, role: 'viewer' });
    mockQuality({ history: [] });
    renderPage();

    expect(await screen.findByText('还没有质量快照')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '记录快照' })).not.toBeInTheDocument();
    expect(screen.getByText(/管理员记录快照/)).toBeInTheDocument();
  });

  it('distinguishes an empty inventory from a healthy report with no findings', async () => {
    mockQuality({ report: emptyReport, findings: emptyFindings, history: [] });
    const { unmount } = renderPage();

    expect(await screen.findByText('暂无 CMDB 资源数据')).toBeInTheDocument();
    expect(screen.getByText('还没有质量快照')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '查看资源数据' })).toHaveAttribute('href', '/cmdb/instances');
    expect(screen.queryByText('当前阈值下没有质量发现')).not.toBeInTheDocument();
    expect(screen.queryByText('无发现')).not.toBeInTheDocument();
    expect(screen.getByText('尚未评估')).toBeInTheDocument();
    unmount();

    cleanupAndReset();
    mockQuality({ report, findings: emptyFindings, history: [] });
    renderPage();
    expect(await screen.findByText('当前阈值下没有质量发现')).toBeInTheDocument();
    expect(screen.getByText('无发现')).toBeInTheDocument();
    expect(screen.queryByText('暂无 CMDB 资源数据')).not.toBeInTheDocument();
  });

  it('shows a retryable failure instead of empty data and recovers', async () => {
    let fail = true;
    server.use(
      http.get('/api/v1/cmdb/quality', () => HttpResponse.json(report)),
      http.get('/api/v1/cmdb/quality/findings', () => {
        if (fail) return new HttpResponse('findings unavailable', { status: 503 });
        return HttpResponse.json(findingsReport);
      }),
      http.get('/api/v1/cmdb/quality/history', () => HttpResponse.json({ items: history, total: history.length })),
    );
    renderPage();

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('findings unavailable');
    expect(screen.queryByText('当前阈值下没有质量发现')).not.toBeInTheDocument();

    fail = false;
    await userEvent.click(within(alert).getByRole('button', { name: '重试' }));
    expect(await screen.findByText('主机类型缺失')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('shows one-snapshot guidance before a trend can be drawn', async () => {
    mockQuality({ history: [history[0]] });
    renderPage();

    expect(await screen.findByText('已记录 1 次快照')).toBeInTheDocument();
    expect(screen.getByText(/再记录一次后显示覆盖率趋势/)).toBeInTheDocument();
  });

  it('renders English labels and finding text', async () => {
    localStorage.setItem('nexus-hilbert-locale', 'en-US');
    mockQuality();
    renderPage();

    expect(await screen.findByRole('heading', { name: 'Data quality' })).toBeInTheDocument();
    expect(await screen.findByText('Host kind missing')).toBeInTheDocument();
    expect(screen.getByText('Critical')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Quality trend' })).toBeInTheDocument();
  });
});

function cleanupAndReset() {
  // React Testing Library's automatic cleanup runs after each test; explicit
  // unmount handles the two renders inside one test without leaking DOM.
  document.body.innerHTML = '';
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  useAuth.setState({ token: null, role: 'admin' });
}
