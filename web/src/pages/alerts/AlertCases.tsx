import { useCallback, useEffect, useMemo, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { Button, EmptyStateCard, Input, PageHeader, PaginationFooter, Textarea } from '@/components/ui';
import { Modal } from '@/components/Modal';
import { ApiError } from '@/api/client';
import { relativeTime } from '@/lib/format';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';
import {
  adjustAlertCasePriority,
  beginCaseObservation,
  claimAlertCase,
  getCasePostmortem,
  closeAlertCase,
  generateAlertCaseAIReport,
  generateAlertCaseReport,
  getAlertCase,
  listAlertCaseReports,
  listAlertCases,
  markCasePendingClose,
  mergeAlertCases,
  previewMergeCase,
  previewSplitCase,
  splitAlertCase,
  upsertCasePostmortem,
  type AlertCase,
  type AlertCasePostmortem,
  type AlertCaseDetail,
  type AlertCaseReport,
  type CaseMergePreview,
  type CasePriority,
  type CaseSplitPreview,
} from '@/api/alertCases';
import { SeverityBadge } from '@/components/alerts/SeverityBadge';
import { normalizeSeverity } from '@/lib/alertSeverity';

const PAGE_SIZE = 30;
const PRIORITIES: CasePriority[] = ['P0', 'P1', 'P2', 'P3', 'P4'];

const STATUS_FILTERS = [
  { key: '', zh: '全部', en: 'All' },
  { key: 'open', zh: '待处理', en: 'Open' },
  { key: 'acknowledged', zh: '处理中', en: 'Acknowledged' },
  { key: 'observing', zh: '观察中', en: 'Observing' },
  { key: 'pending_close', zh: '待关闭', en: 'Pending close' },
  { key: 'closed', zh: '已关闭', en: 'Closed' },
];

function caseStatusLabel(status: string, tr: (zh: string, en: string) => string) {
  switch (status) {
    case 'open':
      return tr('待处理', 'Open');
    case 'acknowledged':
      return tr('处理中', 'Acknowledged');
    case 'observing':
      return tr('观察中', 'Observing');
    case 'pending_close':
      return tr('待关闭', 'Pending close');
    case 'closed':
      return tr('已关闭', 'Closed');
    case 'merged':
      return tr('已合并', 'Merged');
    default:
      return status;
  }
}

function priorityTone(priority: string) {
  switch (priority) {
    case 'P0':
      return 'border-red-500/60 bg-red-500/15 text-red-300';
    case 'P1':
      return 'border-orange-500/60 bg-orange-500/15 text-orange-300';
    case 'P2':
      return 'border-amber-500/50 bg-amber-500/10 text-amber-300';
    case 'P3':
      return 'border-sky-500/40 bg-sky-500/10 text-sky-300';
    default:
      return 'border-zinc-700 bg-zinc-900 text-zinc-400';
  }
}

export default function AlertCasesPage() {
  const { tr } = useI18n();
  const [items, setItems] = useState<AlertCase[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [statusFilter, setStatusFilter] = useState('open');
  const [priorityFilter, setPriorityFilter] = useState('');
  const [page, setPage] = useState(0);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [detail, setDetail] = useState<AlertCaseDetail | null>(null);
  const [reports, setReports] = useState<AlertCaseReport[]>([]);
  const [postmortem, setPostmortem] = useState<AlertCasePostmortem | null>(null);
  const [pmConclusion, setPmConclusion] = useState('');
  const [pmImpact, setPmImpact] = useState('');
  const [pmGaps, setPmGaps] = useState('');
  const [pmRootCause, setPmRootCause] = useState('undetermined');
  const [pmBusy, setPmBusy] = useState(false);
  const [reportBusy, setReportBusy] = useState(false);
  const [aiReportBusy, setAiReportBusy] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [actionBusy, setActionBusy] = useState(false);
  const [actionErr, setActionErr] = useState<string | null>(null);
  const [priorityDraft, setPriorityDraft] = useState<CasePriority>('P3');
  const [reason, setReason] = useState('');
  const [actionMode, setActionMode] = useState<'none' | 'priority' | 'close' | 'merge' | 'split'>('none');
  const [mergeTargetId, setMergeTargetId] = useState('');
  const [mergePreview, setMergePreview] = useState<CaseMergePreview | null>(null);
  const [splitSelected, setSplitSelected] = useState<number[]>([]);
  const [splitPreview, setSplitPreview] = useState<CaseSplitPreview | null>(null);

  const fetchCases = useCallback(
    async (opts?: { silent?: boolean }) => {
      if (!opts?.silent) setLoading(true);
      else setRefreshing(true);
      try {
        const res = await listAlertCases({
          status: statusFilter || undefined,
          priority: priorityFilter || undefined,
          page: page + 1,
          pageSize: PAGE_SIZE,
        });
        setItems(res.items ?? []);
        setTotal(res.total ?? 0);
        setErr(null);
      } catch (e) {
        if ((e as Error).name !== 'AbortError') {
          setErr(e instanceof ApiError ? e.message : (e as Error).message);
        }
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [statusFilter, priorityFilter, page]
  );

  useEffect(() => {
    void fetchCases();
  }, [fetchCases]);

  const loadDetail = useCallback(async (id: number) => {
    setSelectedId(id);
    setDetailLoading(true);
    setActionErr(null);
    setActionMode('none');
    setReason('');
    setMergeTargetId('');
    setMergePreview(null);
    setSplitSelected([]);
    setSplitPreview(null);
    try {
      const [d, reps, pm] = await Promise.all([
        getAlertCase(id),
        listAlertCaseReports(id).catch(() => ({ items: [], total: 0 })),
        getCasePostmortem(id).catch(() => null),
      ]);
      setDetail(d);
      setReports(reps.items ?? []);
      setPostmortem(pm);
      setPmConclusion(pm?.conclusion ?? '');
      setPmImpact(pm?.actual_impact ?? '');
      setPmGaps(pm?.evidence_gaps ?? '');
      setPmRootCause(pm?.root_cause_status ?? 'undetermined');
      const p = d.case.priority;
      if (PRIORITIES.includes(p as CasePriority)) setPriorityDraft(p as CasePriority);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
      setDetail(null);
    } finally {
      setDetailLoading(false);
    }
  }, []);

  const refreshAfterMutation = async (id: number) => {
    await fetchCases({ silent: true });
    await loadDetail(id);
  };

  const claim = async () => {
    if (!detail) return;
    setActionBusy(true);
    setActionErr(null);
    try {
      await claimAlertCase(detail.case.id, detail.case.row_version);
      await refreshAfterMutation(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const submitPriority = async () => {
    if (!detail) return;
    if (!reason.trim()) {
      setActionErr(tr('请填写调级原因', 'Please add a priority reason'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      await adjustAlertCasePriority(
        detail.case.id,
        priorityDraft,
        reason.trim(),
        detail.case.row_version
      );
      await refreshAfterMutation(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const submitClose = async () => {
    if (!detail) return;
    if (!reason.trim()) {
      setActionErr(tr('请填写结案原因', 'Please add a close reason'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      await closeAlertCase(detail.case.id, reason.trim(), detail.case.row_version);
      await refreshAfterMutation(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const generateReport = async () => {
    if (!detail) return;
    setReportBusy(true);
    setActionErr(null);
    try {
      await generateAlertCaseReport(detail.case.id);
      const reps = await listAlertCaseReports(detail.case.id);
      setReports(reps.items ?? []);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setReportBusy(false);
    }
  };

  const observe = async () => {
    if (!detail) return;
    setActionBusy(true);
    setActionErr(null);
    try {
      await beginCaseObservation(detail.case.id, detail.case.row_version);
      await refreshAfterMutation(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const pendingClose = async () => {
    if (!detail) return;
    setActionBusy(true);
    setActionErr(null);
    try {
      await markCasePendingClose(detail.case.id, detail.case.row_version);
      await refreshAfterMutation(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const runMergePreview = async () => {
    if (!detail) return;
    const targetId = Number(mergeTargetId.trim());
    if (!Number.isFinite(targetId) || targetId <= 0) {
      setActionErr(tr('请输入有效的目标案例 ID', 'Enter a valid target case ID'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      setMergePreview(await previewMergeCase(targetId, detail.case.id));
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
      setMergePreview(null);
    } finally {
      setActionBusy(false);
    }
  };

  const submitMerge = async () => {
    if (!detail || !mergePreview) return;
    if (!reason.trim()) {
      setActionErr(tr('请填写合并原因', 'Please add a merge reason'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      await mergeAlertCases(mergePreview.target_id, detail.case.id, reason.trim(), 0, 0);
      setSelectedId(null);
      setDetail(null);
      await fetchCases({ silent: true });
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const runSplitPreview = async () => {
    if (!detail) return;
    if (splitSelected.length === 0) {
      setActionErr(tr('请选择要拆出的成员', 'Select episodes to split out'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      setSplitPreview(await previewSplitCase(detail.case.id, splitSelected));
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
      setSplitPreview(null);
    } finally {
      setActionBusy(false);
    }
  };

  const submitSplit = async () => {
    if (!detail || !splitPreview) return;
    if (!reason.trim()) {
      setActionErr(tr('请填写拆分原因', 'Please add a split reason'));
      return;
    }
    setActionBusy(true);
    setActionErr(null);
    try {
      await splitAlertCase(detail.case.id, splitSelected, reason.trim(), detail.case.row_version);
      await fetchCases({ silent: true });
      await loadDetail(detail.case.id);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const toggleSplitMember = (episodeId: number) => {
    setSplitPreview(null);
    setSplitSelected((cur) =>
      cur.includes(episodeId) ? cur.filter((id) => id !== episodeId) : [...cur, episodeId]
    );
  };

  const savePostmortem = async () => {
    if (!detail) return;
    if (!pmConclusion.trim()) {
      setActionErr(tr('请填写复盘结论', 'Please add a postmortem conclusion'));
      return;
    }
    setPmBusy(true);
    setActionErr(null);
    try {
      const pm = await upsertCasePostmortem(detail.case.id, {
        root_cause_status: pmRootCause,
        conclusion: pmConclusion.trim(),
        actual_impact: pmImpact.trim(),
        evidence_gaps: pmGaps.trim(),
      });
      setPostmortem(pm);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setPmBusy(false);
    }
  };

  const generateAIReport = async () => {
    if (!detail) return;
    setAiReportBusy(true);
    setActionErr(null);
    try {
      await generateAlertCaseAIReport(detail.case.id);
      const reps = await listAlertCaseReports(detail.case.id);
      setReports(reps.items ?? []);
    } catch (e) {
      setActionErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setAiReportBusy(false);
    }
  };

  const activeFilter = Boolean(statusFilter || priorityFilter);
  const summary = useMemo(() => {
    let pending = 0;
    for (const c of items) {
      if (c.priority_pending_review) pending++;
    }
    return { pending };
  }, [items]);

  return (
    <>
      <main className="anim-fade flex flex-1 flex-col overflow-hidden">
        <PageHeader
          title={tr('故障事件', 'Fault cases')}
          subtitle={tr(
            `当前筛选 ${total} 起 · 本页待复核优先级 ${summary.pending}`,
            `${total} cases in current filter · ${summary.pending} pending priority review on this page`
          )}
          actions={
            <Button
              variant="outline"
              size="sm"
              type="button"
              onClick={() => fetchCases()}
              disabled={loading || refreshing}
              className="inline-flex items-center gap-1.5 px-2.5 py-1.5"
            >
              <RefreshCw size={12} className={cn(refreshing && 'animate-spin')} />
              {tr('刷新', 'Refresh')}
            </Button>
          }
          extra={
            <div className="flex flex-wrap items-center gap-3 text-xs text-zinc-400">
              <div className="inline-flex items-center gap-1.5">
                <span className="text-zinc-500">{tr('状态', 'Status')}</span>
                <div className="flex flex-wrap gap-1">
                  {STATUS_FILTERS.map((opt) => (
                    <Button
                      key={opt.key || '_all'}
                      variant="outline"
                      size="sm"
                      type="button"
                      onClick={() => {
                        setPage(0);
                        setStatusFilter(opt.key);
                      }}
                      className={cn(
                        'rounded-md border px-2 py-0.5 text-[11px]',
                        statusFilter === opt.key
                          ? 'border-zinc-600 bg-zinc-800 text-zinc-100'
                          : 'text-zinc-400'
                      )}
                    >
                      {tr(opt.zh, opt.en)}
                    </Button>
                  ))}
                </div>
              </div>
              <div className="inline-flex items-center gap-1.5">
                <span className="text-zinc-500">{tr('优先级', 'Priority')}</span>
                <div className="flex gap-1">
                  {['', ...PRIORITIES].map((p) => (
                    <Button
                      key={p || '_all'}
                      variant="outline"
                      size="sm"
                      type="button"
                      onClick={() => {
                        setPage(0);
                        setPriorityFilter(p);
                      }}
                      className={cn(
                        'rounded-md border px-2 py-0.5 text-[11px]',
                        priorityFilter === p
                          ? 'border-zinc-600 bg-zinc-800 text-zinc-100'
                          : 'text-zinc-400'
                      )}
                    >
                      {p || tr('全部', 'All')}
                    </Button>
                  ))}
                </div>
              </div>
            </div>
          }
        />

        <div className="flex-1 overflow-y-auto">
          {err && (
            <div className="m-6 rounded-lg border border-red-500/40 bg-red-500/5 px-4 py-3 text-sm text-red-300">
              {tr('加载失败：', 'Load failed: ')}
              {err}
            </div>
          )}
          {loading ? (
            <div className="flex h-40 items-center justify-center text-sm text-zinc-500">
              {tr('加载中…', 'Loading…')}
            </div>
          ) : items.length === 0 ? (
            <EmptyStateCard
              className="mx-6 my-4"
              title={tr('当前没有匹配的故障事件', 'No matching fault cases')}
              hint={tr(
                '聚合任务尚未生成事件，或当前筛选下没有结果',
                'Case aggregation has not produced cases yet, or none match the filter'
              )}
              action={
                activeFilter && (
                  <Button
                    onClick={() => {
                      setStatusFilter('');
                      setPriorityFilter('');
                      setPage(0);
                    }}
                  >
                    {tr('清除筛选', 'Clear filters')}
                  </Button>
                )
              }
            />
          ) : (
            <table className="w-full text-xs">
              <thead className="sticky top-0 whitespace-nowrap bg-zinc-950 text-left text-[11px] uppercase tracking-wider text-zinc-500">
                <tr className="border-b border-zinc-800">
                  <th className="px-4 py-2 font-medium">{tr('优先级', 'Priority')}</th>
                  <th className="px-4 py-2 font-medium">{tr('状态', 'Status')}</th>
                  <th className="px-4 py-2 font-medium">{tr('锚点 / 故障族', 'Anchor / Family')}</th>
                  <th className="px-4 py-2 font-medium">{tr('最高等级', 'Top severity')}</th>
                  <th className="px-4 py-2 font-medium">{tr('成员', 'Members')}</th>
                  <th className="px-4 py-2 font-medium">{tr('开始', 'Started')}</th>
                  <th className="px-4 py-2 font-medium">{tr('最近变化', 'Last change')}</th>
                  <th className="px-4 py-2 font-medium">{tr('责任人', 'Owner')}</th>
                </tr>
              </thead>
              <tbody>
                {items.map((c) => (
                  <tr
                    key={c.id}
                    onClick={() => void loadDetail(c.id)}
                    className="cursor-pointer border-b border-zinc-900 hover:bg-zinc-900/30"
                  >
                    <td className="whitespace-nowrap px-4 py-2.5">
                      <span
                        className={cn(
                          'inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-medium',
                          priorityTone(c.priority)
                        )}
                      >
                        {c.priority}
                        {c.priority_pending_review && (
                          <span className="text-[10px] opacity-80">{tr('待核验', 'Review')}</span>
                        )}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-zinc-300">
                      {caseStatusLabel(c.status, tr)}
                    </td>
                    <td className="px-4 py-2.5">
                      <div className="font-medium text-zinc-200">{c.anchor}</div>
                      <div className="text-[11px] text-zinc-500">{c.fault_family}</div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5">
                      {c.peak_severity ? (
                        <SeverityBadge severity={normalizeSeverity(c.peak_severity) ?? c.peak_severity} />
                      ) : (
                        <span className="text-zinc-500">—</span>
                      )}
                    </td>
                    <td className="px-4 py-2.5 text-zinc-400">{c.member_count}</td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-zinc-400">
                      {relativeTime(c.started_at)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-zinc-400">
                      {relativeTime(c.last_changed_at)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-zinc-400">
                      {c.owner_user_id ? `#${c.owner_user_id}` : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <PaginationFooter
            page={page}
            pageSize={PAGE_SIZE}
            shown={items.length}
            total={total}
            loading={loading || refreshing}
            matchLabel={activeFilter}
            className="px-6"
            onPageChange={setPage}
          />
        </div>
      </main>

      {selectedId != null && (
        <Modal
          open
          onClose={() => {
            setSelectedId(null);
            setDetail(null);
          }}
          title={detail ? tr(`故障事件 #${detail.case.id}`, `Fault case #${detail.case.id}`) : tr('故障事件', 'Fault case')}
          footer={
            detail && (
              <div className="flex w-full flex-wrap items-center justify-end gap-2">
                {detail.case.owner_user_id == null && detail.case.status !== 'closed' && detail.case.status !== 'merged' && (
                  <Button variant="outline" size="sm" onClick={claim} disabled={actionBusy}>
                    {tr('认领', 'Claim')}
                  </Button>
                )}
                {detail.case.status !== 'closed' && detail.case.status !== 'merged' && (
                  <>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setActionMode(actionMode === 'priority' ? 'none' : 'priority');
                        setReason('');
                        setActionErr(null);
                      }}
                      disabled={actionBusy}
                    >
                      {tr('调整优先级', 'Adjust priority')}
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setActionMode(actionMode === 'merge' ? 'none' : 'merge');
                        setReason('');
                        setMergePreview(null);
                        setActionErr(null);
                      }}
                      disabled={actionBusy}
                    >
                      {tr('合并', 'Merge')}
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setActionMode(actionMode === 'split' ? 'none' : 'split');
                        setReason('');
                        setSplitSelected([]);
                        setSplitPreview(null);
                        setActionErr(null);
                      }}
                      disabled={actionBusy}
                    >
                      {tr('拆分', 'Split')}
                    </Button>
                    {detail.case.status !== 'observing' && detail.case.status !== 'pending_close' && (
                      <Button variant="outline" size="sm" onClick={observe} disabled={actionBusy}>
                        {tr('开始观察', 'Start observation')}
                      </Button>
                    )}
                    {detail.case.status === 'observing' && (
                      <Button variant="outline" size="sm" onClick={pendingClose} disabled={actionBusy}>
                        {tr('转待关闭', 'Mark pending close')}
                      </Button>
                    )}
                    {detail.case.status === 'pending_close' && (
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          setActionMode(actionMode === 'close' ? 'none' : 'close');
                          setReason('');
                          setActionErr(null);
                        }}
                        disabled={actionBusy}
                        className="text-emerald-300"
                      >
                        {tr('结案', 'Close case')}
                      </Button>
                    )}
                  </>
                )}
              </div>
            )
          }
        >
          {detailLoading ? (
            <div className="py-8 text-center text-sm text-zinc-500">{tr('加载中…', 'Loading…')}</div>
          ) : detail ? (
            <div className="max-h-[70vh] space-y-4 overflow-y-auto">
              <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
                <span className={cn('rounded border px-1.5 py-0.5 font-medium', priorityTone(detail.case.priority))}>
                  {detail.case.priority}
                </span>
                {detail.case.priority_pending_review && (
                  <span className="rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 text-amber-300">
                    {tr('优先级待核验', 'Priority needs review')}
                  </span>
                )}
                <span>{caseStatusLabel(detail.case.status, tr)}</span>
                <span>{detail.case.anchor}</span>
                <span>{detail.case.fault_family}</span>
                <span>{tr('版本', 'Version')} {detail.case.row_version}</span>
              </div>

              {actionErr && (
                <div className="rounded border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
                  {actionErr}
                </div>
              )}

              {actionMode === 'merge' && (
                <div className="space-y-2 rounded-md border border-zinc-800 p-3">
                  <div className="text-xs text-zinc-400">
                    {tr('将本案例合并到目标案例 ID', 'Merge this case into target case ID')}
                  </div>
                  <div className="flex gap-2">
                    <Input
                      value={mergeTargetId}
                      onChange={(e) => {
                        setMergeTargetId(e.target.value);
                        setMergePreview(null);
                      }}
                      placeholder={tr('目标案例 ID', 'Target case ID')}
                    />
                    <Button variant="outline" size="sm" onClick={() => void runMergePreview()} disabled={actionBusy}>
                      {tr('预览', 'Preview')}
                    </Button>
                  </div>
                  {mergePreview && (
                    <div className="rounded border border-zinc-800 px-2.5 py-2 text-[11px] text-zinc-400">
                      <div>
                        {tr('目标成员', 'Target members')}: {mergePreview.target_members} ·{' '}
                        {tr('迁入成员', 'Moving members')}: {mergePreview.source_members} ·{' '}
                        {tr('目标优先级', 'Target priority')}: {mergePreview.target_priority}
                      </div>
                      <Textarea
                        className="mt-2"
                        rows={2}
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                        placeholder={tr('合并原因', 'Merge reason')}
                      />
                      <Button className="mt-2" size="sm" onClick={() => void submitMerge()} disabled={actionBusy}>
                        {tr('确认合并', 'Confirm merge')}
                      </Button>
                    </div>
                  )}
                </div>
              )}

              {actionMode === 'split' && (
                <div className="space-y-2 rounded-md border border-zinc-800 p-3">
                  <div className="text-xs text-zinc-400">
                    {tr('勾选要拆出的成员（必须是非空真子集）', 'Select a non-empty proper subset to split out')}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {detail.members.map((m) => (
                      <label key={m.episode_id} className="inline-flex items-center gap-1 text-[11px] text-zinc-300">
                        <input
                          type="checkbox"
                          checked={splitSelected.includes(m.episode_id)}
                          onChange={() => toggleSplitMember(m.episode_id)}
                        />
                        #{m.episode_id} {m.rule_name}
                      </label>
                    ))}
                  </div>
                  <Button variant="outline" size="sm" onClick={() => void runSplitPreview()} disabled={actionBusy}>
                    {tr('预览拆分', 'Preview split')}
                  </Button>
                  {splitPreview && (
                    <div className="rounded border border-zinc-800 px-2.5 py-2 text-[11px] text-zinc-400">
                      <div>
                        {tr('新案例成员', 'New case members')}: {splitPreview.selected_episode_ids.length} ·{' '}
                        {tr('新优先级', 'New priority')}: {splitPreview.new_priority} ·{' '}
                        {tr('保留优先级', 'Remaining priority')}: {splitPreview.remaining_priority}
                      </div>
                      <Textarea
                        className="mt-2"
                        rows={2}
                        value={reason}
                        onChange={(e) => setReason(e.target.value)}
                        placeholder={tr('拆分原因', 'Split reason')}
                      />
                      <Button className="mt-2" size="sm" onClick={() => void submitSplit()} disabled={actionBusy}>
                        {tr('确认拆分', 'Confirm split')}
                      </Button>
                    </div>
                  )}
                </div>
              )}

              {actionMode === 'priority' && (
                <div className="space-y-2 rounded-md border border-zinc-800 p-3">
                  <div className="flex flex-wrap gap-1">
                    {PRIORITIES.map((p) => (
                      <Button
                        key={p}
                        variant="outline"
                        size="sm"
                        type="button"
                        onClick={() => setPriorityDraft(p)}
                        className={cn(
                          'rounded border px-2 py-0.5 text-[11px]',
                          priorityDraft === p ? 'border-zinc-500 bg-zinc-800 text-zinc-100' : 'text-zinc-400'
                        )}
                      >
                        {p}
                      </Button>
                    ))}
                  </div>
                  <Textarea
                    rows={2}
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder={tr('调级原因与证据', 'Reason and evidence for the priority change')}
                  />
                  <Button size="sm" onClick={submitPriority} disabled={actionBusy}>
                    {actionBusy ? tr('提交中…', 'Submitting…') : tr('确认调级', 'Apply priority')}
                  </Button>
                </div>
              )}

              {actionMode === 'close' && (
                <div className="space-y-2 rounded-md border border-zinc-800 p-3">
                  <Textarea
                    rows={2}
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder={tr('结案原因与恢复验证', 'Close reason and recovery verification')}
                  />
                  <Button size="sm" onClick={submitClose} disabled={actionBusy}>
                    {actionBusy ? tr('提交中…', 'Submitting…') : tr('确认结案', 'Confirm close')}
                  </Button>
                </div>
              )}

              {detail.case.status === 'closed' && (
                <section className="space-y-2 rounded-md border border-zinc-800 p-3">
                  <div className="text-xs font-medium text-zinc-300">{tr('复盘', 'Postmortem')}</div>
                  <div className="flex flex-wrap gap-1">
                    {['undetermined', 'confirmed'].map((v) => (
                      <Button
                        key={v}
                        variant="outline"
                        size="sm"
                        type="button"
                        onClick={() => setPmRootCause(v)}
                        className={cn(
                          'rounded border px-2 py-0.5 text-[11px]',
                          pmRootCause === v ? 'border-zinc-500 bg-zinc-800 text-zinc-100' : 'text-zinc-400'
                        )}
                      >
                        {v === 'confirmed' ? tr('根因确认', 'Root cause confirmed') : tr('根因未确定', 'Root cause undetermined')}
                      </Button>
                    ))}
                  </div>
                  <Textarea
                    rows={2}
                    value={pmConclusion}
                    onChange={(e) => setPmConclusion(e.target.value)}
                    placeholder={tr('复盘结论', 'Postmortem conclusion')}
                  />
                  <Textarea
                    rows={2}
                    value={pmImpact}
                    onChange={(e) => setPmImpact(e.target.value)}
                    placeholder={tr('实际影响', 'Actual impact')}
                  />
                  <Textarea
                    rows={2}
                    value={pmGaps}
                    onChange={(e) => setPmGaps(e.target.value)}
                    placeholder={tr('证据缺口', 'Evidence gaps')}
                  />
                  <div className="flex items-center gap-2">
                    <Button size="sm" onClick={() => void savePostmortem()} disabled={pmBusy}>
                      {pmBusy ? tr('保存中…', 'Saving…') : tr('保存复盘', 'Save postmortem')}
                    </Button>
                    {postmortem && (
                      <span className="text-[11px] text-zinc-500">
                        {tr('已保存', 'Saved')} · {relativeTime(postmortem.updated_at)}
                      </span>
                    )}
                  </div>
                </section>
              )}

              <section>
                <div className="mb-1.5 flex items-center justify-between text-xs font-medium text-zinc-300">
                  <span>
                    {tr('根因报告', 'Root-cause reports')} · {reports.length}
                  </span>
                  <div className="flex gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => void generateReport()}
                      disabled={reportBusy}
                    >
                      {reportBusy
                        ? tr('生成中…', 'Generating…')
                        : tr('生成基线报告', 'Generate baseline report')}
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => void generateAIReport()}
                      disabled={aiReportBusy}
                    >
                      {aiReportBusy ? tr('排队中…', 'Queuing…') : tr('AI 调查', 'AI investigation')}
                    </Button>
                  </div>
                </div>
                {reports.length === 0 ? (
                  <div className="rounded border border-zinc-800 px-2.5 py-1.5 text-[11px] text-zinc-500">
                    {tr('暂无报告', 'No reports yet')}
                  </div>
                ) : (
                  <div className="space-y-1">
                    {reports.map((r) => (
                      <div key={r.id} className="rounded border border-zinc-800 px-2.5 py-1.5 text-[11px]">
                        <div className="flex flex-wrap items-center gap-2 text-zinc-300">
                          <span className="font-medium">#{r.run_no}</span>
                          <span>{r.kind}</span>
                          <span className={r.status === 'ready' ? 'text-emerald-300' : 'text-amber-300'}>
                            {r.status}
                          </span>
                          <span className="text-zinc-500">{relativeTime(r.created_at)}</span>
                        </div>
                        {r.summary && <div className="mt-1 text-zinc-300">{r.summary}</div>}
                        {r.findings_md && (
                          <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-words text-[10px] text-zinc-400">
                            {r.findings_md}
                          </pre>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>

              <section>
                <div className="mb-1.5 text-xs font-medium text-zinc-300">
                  {tr('成员告警', 'Member episodes')} · {detail.members.length}
                </div>
                <div className="space-y-1">
                  {detail.members.map((m) => (
                    <div
                      key={m.episode_id}
                      className="flex flex-wrap items-center gap-2 rounded border border-zinc-800 px-2.5 py-1.5 text-xs"
                    >
                      <SeverityBadge severity={normalizeSeverity(m.severity) ?? m.severity} />
                      <span className="font-medium text-zinc-200">{m.display_name || m.rule_name}</span>
                      <span className="text-zinc-500">#{m.episode_id}</span>
                      <span className={m.state === 'firing' ? 'text-red-300' : 'text-zinc-400'}>
                        {m.state}
                      </span>
                      <span className="text-zinc-500">
                        {tr('观测', 'Observed')} {m.observed_count}
                      </span>
                    </div>
                  ))}
                </div>
              </section>

              <section>
                <div className="mb-1.5 text-xs font-medium text-zinc-300">
                  {tr('资源匹配', 'Resource matches')} · {detail.resources?.length ?? 0}
                </div>
                <div className="space-y-1">
                  {(detail.resources ?? []).length === 0 ? (
                    <div className="rounded border border-zinc-800 px-2.5 py-1.5 text-[11px] text-zinc-500">
                      {tr('暂无资源匹配结果', 'No resource matches yet')}
                    </div>
                  ) : (
                    (detail.resources ?? []).map((r, idx) => (
                      <div
                        key={`${r.episode_id}-${r.role}-${r.revision}-${idx}`}
                        className="flex flex-wrap items-center gap-2 rounded border border-zinc-800 px-2.5 py-1.5 text-[11px]"
                      >
                        <span className="font-medium text-zinc-300">{r.role}</span>
                        <span className="text-zinc-400">{r.entity_type || '—'}</span>
                        <span className={r.status === 'matched' ? 'text-emerald-300' : 'text-zinc-400'}>
                          {r.status}
                        </span>
                        {r.ci_id != null && <span className="text-zinc-500">CI #{r.ci_id}</span>}
                        {r.canonical_key && <span className="text-zinc-500">{r.canonical_key}</span>}
                        <span className="text-zinc-600">
                          {tr('轮次', 'Episode')} #{r.episode_id}
                        </span>
                      </div>
                    ))
                  )}
                </div>
              </section>

              <section>
                <div className="mb-1.5 text-xs font-medium text-zinc-300">
                  {tr('时间线', 'Timeline')} · {detail.events.length}
                </div>
                <div className="space-y-1">
                  {detail.events.map((ev) => (
                    <div key={ev.id} className="rounded border border-zinc-800 px-2.5 py-1.5 text-[11px] text-zinc-400">
                      <span className="font-medium text-zinc-300">{ev.event_type}</span>
                      <span className="ml-2 text-zinc-500">{relativeTime(ev.occurred_at)}</span>
                      {ev.payload != null && (
                        <pre className="mt-1 overflow-x-auto whitespace-pre-wrap break-all text-[10px] text-zinc-500">
                          {JSON.stringify(ev.payload)}
                        </pre>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            </div>
          ) : (
            <div className="py-8 text-center text-sm text-zinc-500">{tr('未找到故障事件', 'Fault case not found')}</div>
          )}
        </Modal>
      )}
    </>
  );
}
