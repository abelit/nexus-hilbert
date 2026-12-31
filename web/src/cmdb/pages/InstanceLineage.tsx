import { useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { ArrowRight, ChevronLeft, ChevronRight, Crosshair, GitBranch, Layers, Maximize2, RefreshCw, Search } from 'lucide-react';

import { Button } from '@/components/ui';
import { EmptyState } from '@/components/ui/EmptyState';
import { Input } from '@/components/ui/Input';
import { Select } from '@/components/ui/Select';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { listCITypes, type CIType } from '../api/citype';
import { describeError } from '../api/http';
import { searchInstances, type SearchPage } from '../api/instance';
import { getLineage, type Lineage, type LineageNode } from '../api/lineage';
import { InstanceDetailPeek } from '../components/InstanceDetailPeek';
import { LineageGraph } from '../components/LineageGraph';
import { WorkspaceBar } from '../components/WorkspaceBar';
import { useCMDBAssistantFacts } from '../lib/assistantFacts';
import { instanceSearchQuery } from '../lib/instance-search';
import { layerModels } from '../lib/model-layers';
import { useCanvasFullscreen } from '../lib/useCanvasFullscreen';
import {
  lineageReasons, lineageStatus, modelLabel, nodeLabel, traceLinks,
  type Direction, type LineageLayout, type Status, type TraceLink,
} from '../lib/lineage';

const pageSize = 20;
const tones = { established: 'text-ok', pending: 'text-warn', missing: 'text-danger', mapping: 'text-info' };

function Pager({ page, count, change }: { page: number; count: number; change(n: number): void }) {
  const { tr } = useI18n();
  const pages = Math.ceil(count / pageSize);
  if (pages < 2) return null;
  return (
    <div className="flex items-center justify-center gap-3 p-2 text-xs text-text-muted">
      <Button size="icon" variant="subtle" aria-label={tr('上一页', 'Previous page')} disabled={page === 1} onClick={() => change(page - 1)}><ChevronLeft size={14} /></Button>
      {page} / {pages}
      <Button size="icon" variant="subtle" aria-label={tr('下一页', 'Next page')} disabled={page >= pages} onClick={() => change(page + 1)}><ChevronRight size={14} /></Button>
    </div>
  );
}

export default function InstanceLineagePage() {
  const { tr } = useI18n();
  const [params, setParams] = useSearchParams();
  const [scope, setScope] = useState('any');
  const [models, setModels] = useState<CIType[]>([]);
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(1);
  const [hits, setHits] = useState<SearchPage>();
  const [searchError, setSearchError] = useState('');
  const [graph, setGraph] = useState<Lineage>();
  const [error, setError] = useState('');
  const [revision, refresh] = useState(0);
  const id = Number(params.get('id'));
  const root = Number.isInteger(id) && id > 0 && id <= 2147483647 ? id : 0;
  const direct = scope === 'any' && /^#?[1-9]\d{0,9}$/.test(query.trim()) ? Number(query.trim().replace('#', '')) : 0;
  const layout: LineageLayout = params.get('layout') === 'layered' ? 'layered' : 'direction';
  const select = (next: number) =>
    setParams((current) => {
      const nextParams = new URLSearchParams(current);
      nextParams.set('id', String(next));
      return nextParams;
    });
  const changeLayout = (next: LineageLayout) =>
    setParams((current) => {
      const nextParams = new URLSearchParams(current);
      if (next === 'layered') nextParams.set('layout', 'layered');
      else nextParams.delete('layout');
      return nextParams;
    }, { replace: true });

  useEffect(() => {
    let live = true;
    void listCITypes()
      .then((got) => { if (live) setModels(got); })
      .catch(() => { if (live) setModels([]); });
    return () => { live = false; };
  }, [revision]);

  const scopeOptions = useMemo(() => [
    ...layerModels(models, tr).flatMap((section) => section.rows.map((model) => ({
      value: model.name,
      label: model.alias || model.name,
      keywords: model.name,
    }))),
    { value: 'any', label: tr('实例（全部模型）', 'Instance (all models)') },
  ], [models, tr]);

  useEffect(() => {
    setSearchError('');
    setHits(undefined);
    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const result = await searchInstances({
          q: instanceSearchQuery(scope === 'any' ? null : scope, query),
          fl: ['name', 'hostname', 'node_name', 'environment'], count: pageSize, page,
        }, controller.signal);
        if (!controller.signal.aborted) setHits(result);
      } catch (err) {
        if (!controller.signal.aborted) setSearchError(describeError(err, tr('查询实例失败', 'Instance search failed')));
      }
    }, query.trim() ? 280 : 0);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [scope, query, page, revision, tr]);

  useEffect(() => {
    setGraph(undefined);
    setError('');
    if (!root) return;
    const controller = new AbortController();
    void getLineage(root, controller.signal).then((data) => {
      if (!controller.signal.aborted) setGraph(data);
    }).catch((err) => {
      if (!controller.signal.aborted) setError(describeError(err, tr('读取链路失败', 'Could not load lineage')));
    });
    return () => controller.abort();
  }, [root, revision, tr]);

  useCMDBAssistantFacts({ root_ci_id: root || null, nodes: graph?.nodes.length, relations: graph?.edges.length, missing: graph?.gaps.length });
  const clear = () => { setPage(1); setQuery(''); };
  const loading = tr('加载中…', 'Loading…');
  const title = tr('实例链路', 'Instance lineage');
  return (
    <div className="flex h-full min-h-0 w-full min-w-0 flex-col">
      <WorkspaceBar leading={<span className="truncate font-semibold text-text">{title}</span>} actions={
        <Button size="sm" onClick={() => refresh(revision + 1)}>
          <RefreshCw size={14} />{tr('刷新', 'Refresh')}
        </Button>
      } />
      <div className="grid min-h-0 min-w-0 flex-1 grid-cols-1 content-start gap-3 overflow-y-auto bg-bg p-3 lg:grid-cols-[246px_minmax(0,1fr)] lg:content-stretch lg:overflow-visible">
        <aside className="flex min-h-0 min-w-0 flex-col rounded-xl border border-border bg-card">
          <div className="space-y-2 border-b border-border p-3">
            <Select className="w-full" aria-label={tr('查询维度', 'Search scope')} value={scope} options={scopeOptions}
              onValueChange={(value) => { setScope(value); clear(); }} />
            <div className="relative">
              <Search size={14} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-text-muted" />
              <Input className="w-full pl-8" aria-label={tr('搜索实例', 'Search instances')} value={query}
                placeholder={scope === 'any' ? tr('关键字或实例 ID', 'Keyword or CI ID') : tr('按关键字搜索', 'Search by keyword')}
                onChange={(e) => { setPage(1); setQuery(e.target.value); }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing && direct && direct <= 2147483647) select(direct);
                }} />
            </div>
            {!!direct && direct <= 2147483647 && <Button size="sm" className="w-full" onClick={() => select(direct)}>{tr('查询实例', 'Trace CI')} #{direct}</Button>}
          </div>
          <div className="max-h-40 min-h-0 overflow-y-auto lg:max-h-none lg:flex-1">
            {searchError ? <p role="alert" className="break-words p-3 text-xs text-danger">{searchError}</p>
              : !hits ? <p className="p-3 text-xs text-text-muted">{loading}</p>
              : !hits.result.length ? <EmptyState className="p-4 text-center" title={tr('未找到可见实例', 'No visible instances')}
                action={query && <Button size="sm" onClick={clear}>{tr('清除筛选', 'Clear search')}</Button>} />
              : hits.result.map((row) => {
                const ci = Number(row.ci_id ?? row._id);
                const name = String(row.name || row.hostname || row.node_name || `CI #${ci}`);
                return (
                  <button type="button" key={ci} aria-pressed={ci === root} title={name} onClick={() => select(ci)}
                    className={cn('block w-full min-w-0 border-b border-border/60 px-3 py-2.5 text-start text-xs hover:bg-card-soft focus-visible:outline-offset-[-2px]',
                      root === ci ? 'bg-accent/10 text-accent' : 'text-text')}>
                    <span className="block truncate font-medium">{name}</span>
                    <span className="mt-1 block truncate text-[11px] text-text-muted">
                      #{ci} · {tr(row.ci_type_alias || row.ci_type, row.ci_type)} {String(row.environment || '')}
                    </span>
                  </button>
                );
              })}
          </div>
          {hits && <Pager count={hits.numfound} page={page} change={setPage} />}
        </aside>
        <main className="min-h-0 min-w-0 lg:overflow-y-auto" data-testid="lineage-workspace">
          {!root ? <div className="rounded-xl border border-border bg-card px-4">
            <EmptyState icon={GitBranch} title={tr('选择实例，查看上下游链路', 'Select an instance to explore its lineage')}
              hint={tr('选择模型或任意实例查询，沿实际关系追溯到基础设施。', 'Trace a model or any CI to its infrastructure.')} />
          </div> : error ? <p role="alert" className="break-words p-4 text-sm text-danger">{error}</p>
            : graph?.root_id === root ? (
              <Explorer key={root} graph={graph} select={select} layout={layout} onLayoutChange={changeLayout} />
            )
            : <p role="status" className="p-4 text-sm text-text-muted">{loading}</p>}
        </main>
      </div>
    </div>
  );
}

function Explorer({
  graph,
  select,
  layout,
  onLayoutChange,
}: {
  graph: Lineage;
  select(id: number): void;
  layout: LineageLayout;
  onLayoutChange(next: LineageLayout): void;
}) {
  const { tr } = useI18n();
  const [direction, setDirection] = useState<Direction>('both');
  const [filter, setFilter] = useState<Status | 'all'>('all');
  const [keyword, setKeyword] = useState('');
  const [page, setPage] = useState(1);
  const [focus, setFocus] = useState<number | TraceLink>(graph.root_id);
  const [center, setCenter] = useState(0);
  const { fullscreen, setFullscreen, close: closeFullscreen, toggleRef } = useCanvasFullscreen();
  const graphPanel = useRef<HTMLDivElement>(null);
  const [peek, setPeek] = useState<LineageNode>();
  const nodes = useMemo(() => new Map(graph.nodes.map((n) => [n.id, n])), [graph]);
  const rows = useMemo(() => traceLinks(graph, direction), [graph, direction]);
  const root = nodes.get(graph.root_id)!;
  const active = typeof focus === 'number' ? nodes.get(focus) : undefined;
  const link = typeof focus !== 'number' ? focus : undefined;
  const labels = lineageStatus(tr);
  const reasons = lineageReasons(tr);
  const edge = link?.edge;
  const describe = (id: number, row: TraceLink) => {
    const node = nodes.get(id);
    return node ? `${node.name || nodeLabel(node, tr)} #${id}` : modelLabel(row.gap?.model || '', tr);
  };
  const needle = keyword.trim().toLowerCase();
  const matches = rows.filter((row) => {
    if (filter !== 'all' && row.status !== filter) return false;
    if (!needle) return true;
    return [describe(row.source, row), describe(row.target, row), row.predicate, row.gap?.rule, row.edge?.evidence,
      nodes.get(row.source)?.model, nodes.get(row.target)?.model].join(' ').toLowerCase().includes(needle);
  });
  const open = (row: TraceLink) => {
    setFocus(row);
    graphPanel.current?.scrollIntoView?.({ block: 'nearest' });
  };
  const endpoint = (id: number) => {
    const node = nodes.get(id);
    if (!node) return null;
    return <Button size="sm" onClick={() => setFocus(id)}>{tr('定位', 'Focus')} #{id}</Button>;
  };

  return (
    <div className="space-y-3 text-xs text-text">
      <section className="min-w-0 rounded-xl border border-border bg-card">
        <div className="flex flex-wrap items-center gap-2 p-3">
          <div className="min-w-0 flex-1 basis-48">
            <h2 className="truncate text-sm font-semibold" title={root.name}>{root.name || nodeLabel(root, tr)} · #{root.id}</h2>
            <p className="mt-1 text-text-muted">{tr('实例', 'CIs')} {graph.nodes.length} · {new Date(graph.as_of).toLocaleString()}</p>
          </div>
          <Select className="max-w-full" aria-label={tr('链路方向', 'Direction')} value={direction}
            onValueChange={(v) => { setDirection(v as Direction); setFocus(root.id); setPage(1); setFilter('all'); }}>
            <option value="both">{tr('完整上下游', 'Both directions')}</option>
            <option value="upstream">{tr('上游', 'Upstream')}</option>
            <option value="downstream">{tr('下游', 'Downstream')}</option>
          </Select>
          <div className="flex items-center gap-0.5 rounded-md border border-border bg-card p-0.5" role="group" aria-label={tr('链路布局', 'Lineage layout')}>
            <Button size="sm" variant="plain" aria-pressed={layout === 'direction'}
              className={cn('rounded px-2 py-1 text-[11px]', layout === 'direction' ? 'bg-card-soft font-medium text-text' : 'text-text-muted hover:text-text')}
              onClick={() => onLayoutChange('direction')}>
              {tr('关系方向', 'Direction')}
            </Button>
            <Button size="sm" variant="plain" aria-pressed={layout === 'layered'}
              className={cn('inline-flex items-center gap-1 rounded px-2 py-1 text-[11px]', layout === 'layered' ? 'bg-card-soft font-medium text-text' : 'text-text-muted hover:text-text')}
              onClick={() => onLayoutChange('layered')}>
              <Layers size={12} aria-hidden="true" />{tr('按层级', 'By layer')}
            </Button>
          </div>
          <Button size="sm" onClick={() => { setFocus(root.id); setCenter((v) => v + 1); }}><Crosshair size={14} />{tr('回到起点', 'Root')}</Button>
          <Button
            ref={toggleRef}
            size="sm"
            variant="outline"
            title={tr('全屏', 'Fullscreen')}
            onClick={() => setFullscreen(true)}
          >
            <Maximize2 size={14} aria-hidden="true" />{tr('全屏', 'Fullscreen')}
          </Button>
        </div>
        {(graph.truncated || graph.filtered) && (
          <p role="status" className="px-3 pb-3 text-warn">
            {graph.filtered && tr('权限限制了可见范围。', 'Access is limited. ')}
            {graph.truncated && tr('链路达到查询上限，请选择更具体的实例。', 'Query limit reached. Select a more specific CI. ')}
            {tr('结果不完整，已暂停缺失判定。', 'Missing checks are suspended for partial results.')}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-1 border-b border-border px-3 pb-2">
          {(['all', 'established', 'pending', 'missing', 'mapping'] as const).map((key) => (
            <Button key={key} size="sm" variant="plain" aria-pressed={filter === key}
              className={cn('rounded-md border', filter === key ? 'border-border bg-card-soft' : 'border-transparent', key !== 'all' && tones[key])}
              onClick={() => { setFilter(key); setPage(1); setKeyword(''); }}>
              {key === 'all' ? tr('全部', 'All') : labels[key]}
              {key !== 'all' && (key !== 'missing' || (!graph.truncated && !graph.filtered)) && <span className="tabular-nums">{rows.filter((r) => r.status === key).length}</span>}
            </Button>
          ))}
        </div>
        <div ref={graphPanel}>
          <LineageGraph center={center} root={root.id} byID={nodes} links={rows} highlight={filter} focus={focus} layout={layout}
            fullscreen={fullscreen} onNode={setFocus} onEdge={setFocus} onExitFullscreen={closeFullscreen} />
        </div>
        <div className="space-y-2 border-t border-border p-3 leading-5 [overflow-wrap:anywhere]" aria-live="polite">
          {active && <div className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1 basis-44">
              <strong>{active.name || active.model} #{active.id}</strong>
              <span className="ml-2 text-text-muted">{[nodeLabel(active, tr), active.environment, active.state].filter(Boolean).join(' · ')}</span>
            </span>
            <Button size="sm" onClick={() => setPeek(active)}>{tr('实例详情', 'CI details')}</Button>
            {active.id !== root.id && <Button size="sm" variant="primary" onClick={() => select(active.id)}>{tr('以此为起点', 'Trace from here')}</Button>}
          </div>}
          {link && <>
            <div className="flex flex-wrap items-center gap-2">
              <strong className={tones[link.status]}>{labels[link.status]}</strong>
              <span>{describe(link.source, link)} → {link.predicate} → {describe(link.target, link)}</span>
              {endpoint(link.source)}{endpoint(link.target)}
            </div>
            {edge && <p className="text-text-muted">
              #{edge.id} · {tr('来源', 'Source')} {edge.evidence || tr('未记录', 'Unknown')}
              {edge.observed_at && ` · ${tr('观测', 'Observed')} ${new Date(edge.observed_at).toLocaleString()}`}
              {edge.confidence != null && ` · ${tr('置信度', 'Confidence')} ${edge.confidence}`}
              {edge.stance && ` · ${edge.stance}`}
              {edge.valid_from && ` · ${tr('生效', 'From')} ${new Date(edge.valid_from).toLocaleString()}`}
              {edge.valid_to && ` · ${tr('截止', 'Until')} ${new Date(edge.valid_to).toLocaleString()}`}
            </p>}
            {!!edge?.reasons?.length && <p className="text-warn">{edge.reasons.map((r) => reasons[r] || r).join(' · ')}</p>}
            {link.gap && <p className="text-danger">{link.gap.rule} · {tr('未查到该类有效记录，需结合架构核实是否适用。虚线端点仅代表模型。', 'No current record of this kind. Verify applicability. The placeholder denotes a model only.')}</p>}
          </>}
          <p className="text-text-muted">{tr('箭头保留入库方向。同源映射用于追溯旧数据，不能证明部署或调用。缺失仅表示所查阶段未见记录。', 'Arrows follow stored direction. Identity links trace legacy records without proving deployment or calls. Missing means no record at the checked stage.')}</p>
        </div>
      </section>
      <section className="rounded-xl border border-border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-2 p-3">
          <h3 className="text-sm font-medium">{tr('关系明细', 'Relation details')} · {matches.length}</h3>
          <Input className="max-w-full sm:w-72" aria-label={tr('筛选链路', 'Filter links')}
            placeholder={tr('实例、关系、来源或规则编号', 'CI, predicate, source or rule')}
            value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(1); }} />
        </div>
        {matches.slice((page - 1) * pageSize, page * pageSize).map((row) => (
          <button type="button" key={row.key} onClick={() => open(row)}
            className={cn('grid w-full grid-cols-1 items-center gap-1.5 border-t border-border px-3 py-2.5 text-start hover:bg-card-soft sm:grid-cols-[6rem_minmax(0,1fr)_9rem_minmax(0,1fr)]', link?.key === row.key && 'bg-accent/10')}>
            <span className={cn('font-medium', tones[row.status])}>{labels[row.status]}</span>
            <span className="truncate" title={describe(row.source, row)}>{describe(row.source, row)}</span>
            <span className="flex min-w-0 items-center gap-1 font-mono text-[11px] text-text-muted"><span className="truncate">{row.predicate}</span><ArrowRight size={12} /></span>
            <span className="truncate" title={describe(row.target, row)}>{describe(row.target, row)}</span>
            <span className="text-text-muted [overflow-wrap:anywhere] sm:col-span-3 sm:col-start-2">
              {row.gap?.rule || [row.edge?.evidence, ...(row.edge?.reasons || []).map((r) => reasons[r] || r)].join(' · ')}
            </span>
          </button>
        ))}
        {!matches.length && <EmptyState title={tr('没有匹配的链路', 'No matching links')}
          action={(keyword || filter !== 'all' || direction !== 'both') && <Button size="sm" onClick={() => {
            setPage(1); setKeyword(''); setDirection('both'); setFilter('all'); setFocus(root.id);
          }}>{tr('清除筛选', 'Clear filters')}</Button>} />}
        <Pager count={matches.length} page={page} change={setPage} />
      </section>
      {peek && <InstanceDetailPeek instanceID={peek.id} typeID={peek.type_id} onClose={() => setPeek(undefined)} />}
    </div>
  );
}
