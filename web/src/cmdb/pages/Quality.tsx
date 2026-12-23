import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { Activity, Database, Layers, RefreshCw, RotateCw, ShieldCheck } from 'lucide-react';
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';

import { Button } from '@/components/ui';
import { Card } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { EmptyState } from '@/components/ui/EmptyState';
import { PageHeader } from '@/components/ui/PageHeader';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';
import { chartTooltipLabelStyle, chartTooltipStyle } from '@/lib/chartTheme';
import { formatNumber, fullDateTime } from '@/lib/format';
import { usePermissions } from '@/store/me';

import {
  getQualityFindings,
  getQualityHistory,
  getQualityReport,
  recordQualitySnapshot,
  type CategoryCoverage,
  type QualityFinding,
  type QualityFindingsReport,
  type QualityReport,
  type QualitySnapshotView,
} from '../api/quality';
import { describeError } from '../api/http';
import { DataTable, type Column } from '../components/DataTable';
import { useToast } from '../components/Toast';
import { useCMDBAssistantFacts } from '../lib/assistantFacts';

type Translator = (zh: string, en: string) => string;

const TREND_LIMIT = 20;

const GOVERNANCE_ORDER = [
  'host.environment',
  'host.owner_team',
  'host.criticality',
  'host.lifecycle_status',
  'service_instance.lifecycle_status',
];

function findingLabel(code: string, tr: Translator): string {
  switch (code) {
    case 'host_classification_missing':
      return tr('主机类型缺失', 'Host kind missing');
    case 'platform_classification_missing':
      return tr('平台类型缺失', 'Platform type missing');
    case 'cluster_classification_missing':
      return tr('集群类型缺失', 'Cluster type missing');
    case 'service_instance_host_missing':
      return tr('服务实例缺少宿主', 'Service instances missing a host');
    case 'governance_missing':
      return tr('治理字段缺失', 'Governance field missing');
    case 'relation_orphan':
      return tr('孤儿关系', 'Orphan relations');
    case 'relation_missing_evidence':
      return tr('关系缺少证据', 'Relations missing evidence');
    case 'identity_stale':
      return tr('外部身份过期', 'Stale external identities');
    case 'lifecycle_missing':
      return tr('生命周期状态缺失', 'Lifecycle status missing');
    default:
      return code || tr('未知发现', 'Unknown finding');
  }
}

function governanceLabel(key: string, tr: Translator): string {
  switch (key) {
    case 'host.environment':
      return tr('主机环境', 'Host environment');
    case 'host.owner_team':
      return tr('负责团队', 'Owner team');
    case 'host.criticality':
      return tr('关键等级', 'Criticality');
    case 'host.lifecycle_status':
      return tr('主机生命周期', 'Host lifecycle');
    case 'service_instance.lifecycle_status':
      return tr('实例生命周期', 'Instance lifecycle');
    default:
      return key;
  }
}

function coverageRatio(withValue: number | undefined, total: number | undefined): number | null {
  if (!total || total <= 0) return null;
  const value = Math.max(0, Math.min(total, withValue ?? 0));
  return value / total;
}

function snapshotTime(input: string, locale: string): string {
  const date = new Date(input);
  if (Number.isNaN(date.getTime())) return '—';
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date);
}

function percentText(ratio: number | null, locale: string): string {
  if (ratio === null || !Number.isFinite(ratio)) return '—';
  return new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 }).format(ratio);
}

function governanceKeys(governance: Record<string, CategoryCoverage> | undefined): string[] {
  if (!governance) return [];
  const keys = Object.keys(governance);
  const ordered = GOVERNANCE_ORDER.filter((key) => key in governance);
  const rest = keys.filter((key) => !GOVERNANCE_ORDER.includes(key)).sort();
  return [...ordered, ...rest];
}

export default function QualityPage() {
  const { tr, locale } = useI18n();
  const { isAdmin } = usePermissions();
  const toast = useToast();

  const [report, setReport] = useState<QualityReport | null>(null);
  const [reportLoading, setReportLoading] = useState(true);
  const [reportError, setReportError] = useState<string | null>(null);

  const [findingsReport, setFindingsReport] = useState<QualityFindingsReport | null>(null);
  const [findingsLoading, setFindingsLoading] = useState(true);
  const [findingsError, setFindingsError] = useState<string | null>(null);

  const [history, setHistory] = useState<QualitySnapshotView[]>([]);
  const [historyLoading, setHistoryLoading] = useState(true);
  const [historyError, setHistoryError] = useState<string | null>(null);

  const [refreshing, setRefreshing] = useState(false);
  const [recording, setRecording] = useState(false);
  const loadSeq = useRef(0);

  const loadAll = useCallback(async () => {
    const seq = ++loadSeq.current;
    setRefreshing(true);
    const [nextReport, nextFindings, nextHistory] = await Promise.allSettled([
      getQualityReport(),
      getQualityFindings(),
      getQualityHistory(TREND_LIMIT),
    ]);
    if (seq !== loadSeq.current) return;

    if (nextReport.status === 'fulfilled') {
      setReport(nextReport.value);
      setReportError(null);
    } else {
      setReportError(describeError(nextReport.reason, tr('无法读取质量概览', 'Could not load the quality overview')));
    }
    if (nextFindings.status === 'fulfilled') {
      setFindingsReport(nextFindings.value);
      setFindingsError(null);
    } else {
      setFindingsError(describeError(nextFindings.reason, tr('无法读取阈值发现', 'Could not load threshold findings')));
    }
    if (nextHistory.status === 'fulfilled') {
      setHistory(nextHistory.value);
      setHistoryError(null);
    } else {
      setHistoryError(describeError(nextHistory.reason, tr('无法读取质量趋势', 'Could not load quality snapshots')));
    }
    setReportLoading(false);
    setFindingsLoading(false);
    setHistoryLoading(false);
    setRefreshing(false);
  }, [tr]);

  useEffect(() => {
    void loadAll();
    return () => {
      // Invalidate in-flight requests when the page or locale changes.
      loadSeq.current += 1;
    };
  }, [loadAll]);

  const recordSnapshot = useCallback(async () => {
    if (recording) return;
    setRecording(true);
    try {
      await recordQualitySnapshot();
      toast.success(tr('已记录质量快照', 'Quality snapshot recorded'));
      await loadAll();
    } catch (failure) {
      toast.error(describeError(failure, tr('无法记录质量快照', 'Could not record the quality snapshot')));
    } finally {
      setRecording(false);
    }
  }, [loadAll, recording, toast, tr]);

  useCMDBAssistantFacts({
    models: report?.models ?? null,
    instances: report?.instances ?? null,
    relations: report?.relations ?? null,
    findings: findingsReport?.total ?? null,
  });

  return (
    <div className="flex h-full min-h-0 w-full min-w-0 flex-col">
      <PageHeader
        title={tr('数据质量', 'Data quality')}
        subtitle={tr(
          'CMDB 分类覆盖、关系完整性、阈值发现与趋势快照。',
          'CMDB classification coverage, relation integrity, threshold findings and trend snapshots.',
        )}
        actions={
          <>
            <Button
              variant="outline"
              size="sm"
              type="button"
              onClick={() => void loadAll()}
              disabled={refreshing}
              className="inline-flex items-center gap-1.5"
            >
              <RefreshCw size={12} className={cn(refreshing && 'animate-spin')} aria-hidden="true" />
              {tr('刷新', 'Refresh')}
            </Button>
            {isAdmin && (
              <Button
                variant="primary"
                size="sm"
                type="button"
                onClick={() => void recordSnapshot()}
                disabled={recording}
              >
                {tr('记录快照', 'Record snapshot')}
              </Button>
            )}
          </>
        }
      />

      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto p-4 sm:p-6">
        <div className="flex min-w-0 flex-col gap-4">
          {reportError && report && (
            <ErrorNotice message={reportError} onRetry={() => void loadAll()} />
          )}

          <OverviewSection
            report={report}
            loading={reportLoading}
            error={reportError}
            onRetry={() => void loadAll()}
          />

          <FindingsSection
            report={report}
            findingsReport={findingsReport}
            loading={findingsLoading}
            error={findingsError}
            onRetry={() => void loadAll()}
            tr={tr}
            locale={locale}
          />

          <TrendSection
            history={history}
            loading={historyLoading}
            error={historyError}
            onRetry={() => void loadAll()}
            recordSnapshot={recordSnapshot}
            recording={recording}
            isAdmin={isAdmin}
            tr={tr}
            locale={locale}
          />

          <div className="grid min-w-0 grid-cols-1 gap-4 xl:grid-cols-2">
            <GovernanceSection
              report={report}
              loading={reportLoading}
              error={reportError}
              onRetry={() => void loadAll()}
              isAdmin={isAdmin}
              tr={tr}
              locale={locale}
            />
            <IntegritySection
              report={report}
              loading={reportLoading}
              error={reportError}
              onRetry={() => void loadAll()}
              tr={tr}
            />
          </div>
        </div>
      </div>
    </div>
  );
}

function SectionHeading({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
      <div className="min-w-0">
        <h2 className="text-sm font-medium text-text">{title}</h2>
        {description && <p className="mt-1 text-xs text-text-muted">{description}</p>}
      </div>
      {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  );
}

function LoadingBlock() {
  const { tr } = useI18n();
  return (
    <div className="flex h-32 items-center justify-center text-xs text-text-muted">
      {tr('加载中…', 'Loading…')}
    </div>
  );
}

function ErrorNotice({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { tr } = useI18n();
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300"
    >
      <span className="min-w-0 flex-1 break-words">{message}</span>
      <Button
        variant="outline"
        size="sm"
        type="button"
        onClick={onRetry}
        className="inline-flex items-center gap-1.5"
      >
        <RotateCw size={12} aria-hidden="true" />
        {tr('重试', 'Retry')}
      </Button>
    </div>
  );
}

function OverviewSection({
  report,
  loading,
  error,
  onRetry,
}: {
  report: QualityReport | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
}) {
  const { tr, locale } = useI18n();

  return (
    <Card className="min-w-0">
      <SectionHeading
        title={tr('当前概览', 'Current overview')}
        description={tr(
          '覆盖率同时显示分子与分母；缺失的分类不会被画成 0%。',
          'Coverage always shows the numerator and denominator; missing classifications are never drawn as 0%.',
        )}
        actions={
          report ? (
            <span className="text-[11px] text-text-faint">
              {tr('生成于', 'Generated')} {fullDateTime(report.generated_at)}
            </span>
          ) : undefined
        }
      />

      {loading && !report ? (
        <LoadingBlock />
      ) : error && !report ? (
        <ErrorNotice message={error} onRetry={onRetry} />
      ) : report ? (
        <>
          <div className="grid grid-cols-3 gap-x-3 gap-y-2 border-b border-border pb-3">
            <InlineTotal label={tr('模型', 'Models')} value={report.models} />
            <InlineTotal label={tr('实例', 'Instances')} value={report.instances} />
            <InlineTotal label={tr('关系', 'Relations')} value={report.relations} />
          </div>

          <div className="mt-4 grid grid-cols-1 gap-x-6 gap-y-4 sm:grid-cols-2 lg:grid-cols-4">
            <CoverageMetric
              title={tr('主机类型覆盖', 'Host kind coverage')}
              ratio={coverageRatio(report.hosts?.with_value, report.hosts?.total)}
              centerLocale={locale}
              legend={[
                { label: tr('有值', 'With value'), value: report.hosts?.with_value ?? 0, tone: 'bg-emerald-500' },
                {
                  label: tr('缺失', 'Missing'),
                  value: report.hosts?.missing ?? 0,
                  tone: (report.hosts?.missing ?? 0) > 0 ? 'bg-amber-500' : 'bg-zinc-500',
                },
              ]}
              ariaLabel={tr('主机类型覆盖', 'Host kind coverage')}
            />
            <CoverageMetric
              title={tr('平台类型覆盖', 'Platform type coverage')}
              ratio={coverageRatio(report.platforms?.with_value, report.platforms?.total)}
              centerLocale={locale}
              legend={[
                { label: tr('有值', 'With value'), value: report.platforms?.with_value ?? 0, tone: 'bg-emerald-500' },
                {
                  label: tr('缺失', 'Missing'),
                  value: report.platforms?.missing ?? 0,
                  tone: (report.platforms?.missing ?? 0) > 0 ? 'bg-amber-500' : 'bg-zinc-500',
                },
              ]}
              ariaLabel={tr('平台类型覆盖', 'Platform type coverage')}
            />
            <CoverageMetric
              title={tr('集群类型覆盖', 'Cluster type coverage')}
              ratio={coverageRatio(report.clusters?.with_value, report.clusters?.total)}
              centerLocale={locale}
              legend={[
                { label: tr('有值', 'With value'), value: report.clusters?.with_value ?? 0, tone: 'bg-emerald-500' },
                {
                  label: tr('缺失', 'Missing'),
                  value: report.clusters?.missing ?? 0,
                  tone: (report.clusters?.missing ?? 0) > 0 ? 'bg-amber-500' : 'bg-zinc-500',
                },
              ]}
              ariaLabel={tr('集群类型覆盖', 'Cluster type coverage')}
            />
            <CoverageMetric
              title={tr('服务实例宿主覆盖', 'Instance host coverage')}
              ratio={coverageRatio(report.service_instances?.with_host, report.service_instances?.total)}
              centerLocale={locale}
              legend={[
                { label: tr('有宿主', 'With host'), value: report.service_instances?.with_host ?? 0, tone: 'bg-emerald-500' },
                {
                  label: tr('缺少宿主', 'Missing host'),
                  value: report.service_instances?.missing_host ?? 0,
                  tone: (report.service_instances?.missing_host ?? 0) > 0 ? 'bg-amber-500' : 'bg-zinc-500',
                },
              ]}
              ariaLabel={tr('服务实例宿主覆盖', 'Service instance host coverage')}
            />
          </div>
        </>
      ) : null}
    </Card>
  );
}

function InlineTotal({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex min-w-0 flex-col sm:flex-row sm:items-baseline sm:gap-2">
      <span className="truncate text-[11px] text-text-faint">{label}</span>
      <span className="text-lg font-semibold tabular-nums text-text">{formatNumber(value)}</span>
    </div>
  );
}

function CoverageMetric({
  title,
  ratio,
  centerLocale,
  legend,
  ariaLabel,
}: {
  title: string;
  ratio: number | null;
  centerLocale: string;
  legend: Array<{ label: string; value: number; tone: string }>;
  ariaLabel: string;
}) {
  const percent = percentText(ratio, centerLocale);
  const clamped = ratio === null ? 0 : Math.max(0, Math.min(1, ratio)) * 100;
  return (
    <div className="flex min-w-0 items-center gap-3">
      <svg
        viewBox="0 0 36 36"
        className="size-12 shrink-0"
        role="img"
        aria-label={`${ariaLabel} ${percent}`}
      >
        <circle cx="18" cy="18" r="15.5" fill="none" stroke="currentColor" strokeWidth="4" className="text-border" />
        {ratio !== null && ratio > 0 && (
          <circle
            cx="18"
            cy="18"
            r="15.5"
            fill="none"
            stroke="currentColor"
            strokeWidth="4"
            strokeLinecap="round"
            strokeDasharray={`${(clamped / 100) * 97.4} 97.4`}
            transform="rotate(-90 18 18)"
            className="text-indigo-500"
          />
        )}
      </svg>
      <div className="min-w-0 flex-1">
        <div className="text-[11px] text-text-faint">{title}</div>
        <div className="mt-0.5 text-base font-semibold tabular-nums text-text">{percent}</div>
        <div className="mt-1 flex flex-col gap-0.5">
          {legend.map((item) => (
            <div key={item.label} className="flex min-w-0 items-center gap-1.5 text-[10px] text-text-faint">
              <span className={`size-2 shrink-0 rounded-full ${item.tone}`} aria-hidden="true" />
              <span className="min-w-0 flex-1 truncate">{item.label}</span>
              <span className="shrink-0 tabular-nums text-text-muted">{formatNumber(item.value)}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

function FindingsSection({
  report,
  findingsReport,
  loading,
  error,
  onRetry,
  tr,
  locale,
}: {
  report: QualityReport | null;
  findingsReport: QualityFindingsReport | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  tr: Translator;
  locale: string;
}) {
  const columns: Column<QualityFinding>[] = [
    {
      key: 'severity',
      header: tr('级别', 'Severity'),
      sortable: true,
      sortValue: (row) => (row.severity === 'critical' ? 0 : row.severity === 'warning' ? 1 : 2),
      cell: (row) => (
        <Chip tone={row.severity === 'critical' ? 'danger' : row.severity === 'warning' ? 'warning' : 'default'}>
          {row.severity === 'critical'
            ? tr('严重', 'Critical')
            : row.severity === 'warning'
              ? tr('警告', 'Warning')
              : row.severity || '—'}
        </Chip>
      ),
    },
    {
      key: 'finding',
      header: tr('发现', 'Finding'),
      sortable: true,
      sortValue: (row) => row.code,
      cell: (row) => {
        const label = findingLabel(row.code, tr);
        return (
          <div className="min-w-0">
            <div className="truncate text-xs font-medium text-text" title={label}>{label}</div>
            <div className="truncate font-mono text-[10px] text-text-faint" title={row.code}>{row.code}</div>
          </div>
        );
      },
    },
    {
      key: 'subject',
      header: tr('对象', 'Subject'),
      sortable: true,
      sortValue: (row) => row.subject ?? '',
      cell: (row) => (
        <span
          className="block max-w-[18rem] truncate font-mono text-[11px] text-text-muted"
          title={row.subject || '—'}
        >
          {row.subject || '—'}
        </span>
      ),
    },
    {
      key: 'ratio',
      header: tr('观测 / 阈值', 'Observed / threshold'),
      align: 'right',
      sortable: true,
      sortValue: (row) => row.observed,
      cell: (row) => (
        <span className="whitespace-nowrap text-[11px] tabular-nums text-text-muted">
          {percentText(Number.isFinite(row.observed) ? row.observed : null, locale)}
          {' / '}
          {percentText(Number.isFinite(row.threshold) ? row.threshold : null, locale)}
        </span>
      ),
    },
  ];

  const total = findingsReport?.total ?? 0;
  const noInventory = Boolean(report && report.models === 0 && report.instances === 0);
  const findingCountChip = findingsReport ? (
    total > 0 ? (
      <Chip tone={findingsReport.findings.some((item) => item.severity === 'critical') ? 'danger' : 'warning'}>
        {tr(`${total} 项`, `${total} findings`)}
      </Chip>
    ) : noInventory ? (
      <Chip>{tr('尚未评估', 'Not evaluated')}</Chip>
    ) : (
      <Chip tone="success">{tr('无发现', 'No findings')}</Chip>
    )
  ) : undefined;

  return (
    <Card className="min-w-0">
      <SectionHeading
        title={tr('阈值发现', 'Threshold findings')}
        description={tr(
          '按默认阈值评估当前质量报告；发现项会列出观测比例和阈值。',
          'The current quality report is evaluated against the default thresholds; every finding shows the observed ratio and threshold.',
        )}
        actions={findingCountChip}
      />

      {loading && !findingsReport ? (
        <LoadingBlock />
      ) : error && !findingsReport ? (
        <ErrorNotice message={error} onRetry={onRetry} />
      ) : findingsReport && total === 0 ? (
        noInventory ? (
          <EmptyState
            icon={Database}
            title={tr('暂无 CMDB 资源数据', 'No CMDB inventory yet')}
            hint={tr(
              '导入资源或接入采集后，质量阈值才会产生评估结果。',
              'Quality thresholds can only evaluate data after resources are imported or collected.',
            )}
            className="flex min-h-52 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
            action={
              <Link
                to="/cmdb/instances"
                className="og-button inline-flex items-center gap-1.5"
                data-size="sm"
                data-variant="outline"
              >
                {tr('查看资源数据', 'View resources')}
              </Link>
            }
          />
        ) : (
          <EmptyState
            icon={ShieldCheck}
            title={tr('当前阈值下没有质量发现', 'No quality findings under the current thresholds')}
            hint={tr(
              '质量报告已经过检查；可以继续查看下方趋势或治理覆盖。',
              'The quality report was evaluated; review the trend and governance coverage below.',
            )}
            className="flex min-h-52 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
          />
        )
      ) : (
        <DataTable
          columns={columns}
          rows={findingsReport?.findings ?? []}
          rowKey={(row) => `${row.code}:${row.metric}:${row.subject ?? ''}`}
          loading={loading}
          error={error}
          onRetry={onRetry}
          storageKey="quality-findings"
          empty={tr('当前阈值下没有质量发现', 'No quality findings under the current thresholds')}
        />
      )}
    </Card>
  );
}

type TrendPoint = {
  label: string;
  hosts: number | null;
  platforms: number | null;
  clusters: number | null;
  instances: number | null;
};

function TrendSection({
  history,
  loading,
  error,
  onRetry,
  recordSnapshot,
  recording,
  isAdmin,
  tr,
  locale,
}: {
  history: QualitySnapshotView[];
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  recordSnapshot: () => Promise<void>;
  recording: boolean;
  isAdmin: boolean;
  tr: Translator;
  locale: string;
}) {
  const points = useMemo<TrendPoint[]>(() => {
    return [...history]
      .sort((left, right) => new Date(left.created_at).getTime() - new Date(right.created_at).getTime())
      .map((snapshot) => ({
        label: snapshotTime(snapshot.created_at, locale),
        hosts: coverageRatio(snapshot.report?.hosts?.with_value, snapshot.report?.hosts?.total),
        platforms: coverageRatio(snapshot.report?.platforms?.with_value, snapshot.report?.platforms?.total),
        clusters: coverageRatio(snapshot.report?.clusters?.with_value, snapshot.report?.clusters?.total),
        instances: coverageRatio(
          snapshot.report?.service_instances?.with_host,
          snapshot.report?.service_instances?.total,
        ),
      }));
  }, [history, locale]);

  const series = [
    { key: 'hosts' as const, label: tr('主机类型', 'Host kind'), color: '#6366f1' },
    { key: 'platforms' as const, label: tr('平台类型', 'Platform type'), color: '#38bdf8' },
    { key: 'clusters' as const, label: tr('集群类型', 'Cluster type'), color: '#22c55e' },
    { key: 'instances' as const, label: tr('实例宿主', 'Instance host'), color: '#f59e0b' },
  ];
  const hasTrendValues = points.some((point) =>
    [point.hosts, point.platforms, point.clusters, point.instances].some((value) => value !== null),
  );

  const recordAction = isAdmin ? (
    <Button variant="outline" size="sm" type="button" onClick={() => void recordSnapshot()} disabled={recording}>
      {tr('记录快照', 'Record snapshot')}
    </Button>
  ) : undefined;

  return (
    <Card className="min-w-0">
      <SectionHeading
        title={tr('质量趋势', 'Quality trend')}
        description={tr(
          '最近记录的分类覆盖率快照；趋势需要至少两次快照。',
          'Classification coverage from recorded snapshots; a trend needs at least two snapshots.',
        )}
        actions={
          history.length > 0 ? (
            <span className="text-[11px] text-text-faint">
              {tr(`最近 ${history.length} 次快照`, `${history.length} snapshots`)}
            </span>
          ) : undefined
        }
      />

      {loading && history.length === 0 ? (
        <LoadingBlock />
      ) : error && history.length === 0 ? (
        <ErrorNotice message={error} onRetry={onRetry} />
      ) : history.length === 0 ? (
        <EmptyState
          icon={Activity}
          title={tr('还没有质量快照', 'No quality snapshots yet')}
          hint={
            isAdmin
              ? tr('记录快照后即可查看覆盖率趋势。', 'Record a snapshot to start tracking coverage trends.')
              : tr(
                  '管理员记录快照后，这里会显示覆盖率趋势。',
                  'An administrator can record snapshots to show coverage trends here.',
                )
          }
          className="flex min-h-52 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
          action={recordAction}
        />
      ) : (
        <>
          {error && <ErrorNotice message={error} onRetry={onRetry} />}
          {history.length < 2 ? (
            <EmptyState
              icon={Activity}
              title={tr('已记录 1 次快照', '1 snapshot recorded')}
              hint={tr(
                `最新快照：${snapshotTime(history[0]?.created_at ?? '', locale)}。再记录一次后显示覆盖率趋势。`,
                `Latest snapshot: ${snapshotTime(history[0]?.created_at ?? '', locale)}. Record another to show the coverage trend.`,
              )}
              className="flex min-h-44 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
              action={recordAction}
            />
          ) : !hasTrendValues ? (
            <EmptyState
              icon={Activity}
              title={tr('快照中没有可比较的覆盖率数据', 'No comparable coverage values in these snapshots')}
              hint={tr(
                '分类覆盖率的分母为 0 时不会生成点位；补充主机/平台/集群或实例后重新记录快照。',
                'Points are omitted when a coverage denominator is zero; add hosts, platforms, clusters or instances and record another snapshot.',
              )}
              className="flex min-h-44 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
              action={recordAction}
            />
          ) : (
            <>
              <div className="h-56 min-w-0" aria-label={tr('质量覆盖率趋势图', 'Quality coverage trend chart')}>
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={points} margin={{ left: 0, right: 12, top: 8, bottom: 0 }} accessibilityLayer>
                    <CartesianGrid stroke="rgb(var(--border))" strokeDasharray="3 3" />
                    <XAxis
                      dataKey="label"
                      tick={{ fontSize: 10, fill: 'rgb(var(--text-muted))' }}
                      minTickGap={45}
                    />
                    <YAxis
                      width={48}
                      domain={[0, 1]}
                      tick={{ fontSize: 10, fill: 'rgb(var(--text-muted))' }}
                      tickFormatter={(value: number) => percentText(value, locale)}
                    />
                    <Tooltip
                      contentStyle={chartTooltipStyle}
                      labelStyle={chartTooltipLabelStyle}
                      formatter={(value, name) => [
                        typeof value === 'number' ? percentText(value, locale) : '—',
                        String(name),
                      ]}
                    />
                    {series.map((item) => (
                      <Line
                        key={item.key}
                        type="monotone"
                        dataKey={item.key}
                        name={item.label}
                        stroke={item.color}
                        strokeWidth={1.5}
                        dot={points.length <= 6}
                        connectNulls={false}
                        isAnimationActive={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              </div>
              <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-text-faint">
                {series.map((item) => (
                  <span key={item.key} className="inline-flex items-center gap-1.5">
                    <span className="h-0.5 w-3 shrink-0" style={{ backgroundColor: item.color }} aria-hidden="true" />
                    {item.label}
                  </span>
                ))}
              </div>
              <div className="sr-only">
                <table>
                  <caption>{tr('质量趋势数据', 'Quality trend data')}</caption>
                  <thead>
                    <tr>
                      <th scope="col">{tr('快照时间', 'Snapshot time')}</th>
                      {series.map((item) => (
                        <th key={item.key} scope="col">{item.label}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {points.map((point) => (
                      <tr key={point.label}>
                        <th scope="row">{point.label}</th>
                        {series.map((item) => (
                          <td key={item.key}>{percentText(point[item.key], locale)}</td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </>
      )}
    </Card>
  );
}

function GovernanceSection({
  report,
  loading,
  error,
  onRetry,
  isAdmin,
  tr,
  locale,
}: {
  report: QualityReport | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  isAdmin: boolean;
  tr: Translator;
  locale: string;
}) {
  const keys = governanceKeys(report?.governance);

  return (
    <Card className="min-w-0">
      <SectionHeading
        title={tr('治理字段覆盖', 'Governance coverage')}
        description={tr(
          '主机和实例的归属、环境、关键等级与生命周期字段填写情况。',
          'Population of host and instance ownership, environment, criticality and lifecycle fields.',
        )}
      />

      {loading && !report ? (
        <LoadingBlock />
      ) : error && !report ? (
        <ErrorNotice message={error} onRetry={onRetry} />
      ) : keys.length === 0 ? (
        <EmptyState
          icon={Layers}
          title={tr('暂无治理字段数据', 'No governance coverage yet')}
          hint={tr(
            '在模型中定义并绑定治理属性后，这里会显示覆盖率。',
            'Coverage appears after governance attributes are defined and bound to the models.',
          )}
          className="flex min-h-44 flex-col items-center justify-center gap-2 px-2 py-4 text-center"
          action={
            isAdmin ? (
              <Link
                to="/cmdb/models"
                className="og-button inline-flex items-center gap-1.5"
                data-size="sm"
                data-variant="outline"
              >
                {tr('查看模型配置', 'View model configuration')}
              </Link>
            ) : undefined
          }
        />
      ) : (
        <div className="flex flex-col divide-y divide-border">
          {keys.map((key) => {
            const coverage = report?.governance?.[key];
            const ratio = coverageRatio(coverage?.with_value, coverage?.total);
            const percent = percentText(ratio, locale);
            const width = ratio === null ? 0 : Math.max(0, Math.min(100, ratio * 100));
            return (
              <div key={key} className="flex min-w-0 flex-col gap-1.5 py-2.5 first:pt-0 last:pb-0">
                <div className="flex min-w-0 items-center justify-between gap-3">
                  <span className="truncate text-xs text-text-muted" title={governanceLabel(key, tr)}>
                    {governanceLabel(key, tr)}
                  </span>
                  <span className="shrink-0 text-[11px] tabular-nums text-text-faint">
                    {percent}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-border">
                  <div className="h-full rounded-full bg-indigo-500" style={{ width: `${width}%` }} />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-x-3 text-[10px] tabular-nums text-text-faint">
                  <span>
                    {formatNumber(coverage?.with_value ?? 0)} / {formatNumber(coverage?.total ?? 0)}
                  </span>
                  <span>
                    {tr(`缺失 ${formatNumber(coverage?.missing ?? 0)}`, `${formatNumber(coverage?.missing ?? 0)} missing`)}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}

function IntegritySection({
  report,
  loading,
  error,
  onRetry,
  tr,
}: {
  report: QualityReport | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  tr: Translator;
}) {
  const relation = report?.relation_quality;
  const identity = report?.identity;
  const lifecycleTotal = report?.lifecycle?.['service_instance.total'];
  const lifecycleMissing = report?.lifecycle?.['service_instance.missing'];
  const metrics: Array<{ label: string; value: number | null }> = [
    { label: tr('孤儿端点', 'Orphan endpoints'), value: relation?.orphan_endpoints ?? 0 },
    { label: tr('孤儿关系类型', 'Orphan relation types'), value: relation?.orphan_relation_type ?? 0 },
    { label: tr('自环关系', 'Self loops'), value: relation?.self_loops ?? 0 },
    { label: tr('缺少证据', 'Missing evidence'), value: relation?.missing_evidence ?? 0 },
    { label: tr('遗留来源', 'Legacy evidence'), value: relation?.legacy_evidence ?? 0 },
    { label: tr('缺少观测时间', 'Missing observed_at'), value: relation?.missing_observed_at ?? 0 },
    { label: tr('过期外部身份', 'Stale external identities'), value: identity?.stale ?? 0 },
    {
      label: tr('生命周期缺失', 'Missing lifecycle'),
      value: lifecycleTotal && lifecycleTotal > 0 ? lifecycleMissing ?? 0 : null,
    },
  ];

  return (
    <Card className="min-w-0">
      <SectionHeading
        title={tr('关系与身份完整性', 'Relation and identity integrity')}
        description={tr(
          `基于 ${formatNumber(relation?.total ?? 0)} 条关系和 ${formatNumber(identity?.total ?? 0)} 个外部身份。`,
          `Across ${formatNumber(relation?.total ?? 0)} relations and ${formatNumber(identity?.total ?? 0)} external identities.`,
        )}
      />

      {loading && !report ? (
        <LoadingBlock />
      ) : error && !report ? (
        <ErrorNotice message={error} onRetry={onRetry} />
      ) : (
        <div className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3 xl:grid-cols-2 2xl:grid-cols-4">
          {metrics.map((item) => (
            <div key={item.label} className="min-w-0">
              <div className="truncate text-[11px] text-text-faint" title={item.label}>{item.label}</div>
              <div
                className={cn(
                  'mt-0.5 text-lg font-semibold tabular-nums',
                  item.value === null ? 'text-text-faint' : item.value > 0 ? 'text-amber-400' : 'text-text',
                )}
              >
                {item.value === null ? '—' : formatNumber(item.value)}
              </div>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}
