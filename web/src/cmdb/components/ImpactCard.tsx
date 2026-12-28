import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type NodeProps,
  type ReactFlowInstance,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { AlertTriangle, ChevronDown, ChevronRight, GitBranch, Maximize2 } from 'lucide-react';

import { Chip, EmptyState } from '@/components/ui';
import { Modal } from '@/components/Modal';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import {
  buildImpactGraph,
  type ImpactAffected,
  type ImpactGraph,
  type ImpactGraphEdge,
  type ImpactNodeSummary,
  type ImpactPlacedNode,
  type ImpactResult,
} from '../lib/impact-graph';
import { modelLabel } from '../lib/lineage';
import { InstanceDetailPeek } from './InstanceDetailPeek';

// The impact chain card the assistant draws inline for cmdb_impact_analysis.
//
// Unlike the exploratory relation graph, this view is ordered by failure
// propagation hops and keeps structural context containers visually distinct
// from affected objects. Every edge carries its relation semantics and
// evidence confidence, and each affected row can expand its full path evidence.

type Translate = (zh: string, en: string) => string;

type ImpactNodeData = {
  node: ImpactPlacedNode;
  onOpen(node: ImpactPlacedNode): void;
};

type FlowNode = Node<ImpactNodeData>;

const MAX_LISTED_AFFECTED = 50;

const RELATION_LABELS: Record<string, [string, string]> = {
  CONTAINS: ['包含', 'Contains'],
  CONTAIN: ['包含', 'Contains'],
  DEPENDS_ON: ['依赖', 'Depends on'],
  RUNS_ON: ['运行于', 'Runs on'],
  DEPLOYED_TO: ['部署于', 'Deployed to'],
  CALLS: ['调用', 'Calls'],
  POWERED_BY: ['供电于', 'Powered by'],
  CONNECTS_TO: ['连接', 'Connects to'],
  REPLICATES_TO: ['复制到', 'Replicates to'],
  PUBLISHES_TO: ['发布到', 'Publishes to'],
  SUBSCRIBES_TO: ['订阅', 'Subscribes to'],
  HAS_MEMBER: ['含有成员', 'Has member'],
  HAS_INSTANCE: ['含有实例', 'Has instance'],
  HAS_LOCATION: ['含有位置', 'Has location'],
  HAS_BELONGING: ['含有归属', 'Has belonging'],
  ALLOCATES: ['分配', 'Allocates'],
  USES: ['使用', 'Uses'],
  ROUTES_TO: ['路由至', 'Routes to'],
  RESOLVES_TO: ['解析至', 'Resolves to'],
};

const EVIDENCE_LABELS: Record<string, [string, string]> = {
  legacy: ['历史数据', 'Legacy'],
  inference: ['推断', 'Inference'],
  observed: ['观测', 'Observed'],
  manual: ['人工', 'Manual'],
  legacy_identity: ['旧身份映射', 'Legacy identity'],
  'service-layers': ['服务层映射', 'Service layers'],
};

function relationLabel(name: string, tr: Translate): string {
  const key = name.trim().toUpperCase();
  const entry = RELATION_LABELS[key];
  return entry ? tr(entry[0], entry[1]) : name || tr('未知关系', 'Unknown relation');
}

function evidenceLabel(source: string, tr: Translate): string {
  const entry = EVIDENCE_LABELS[source];
  return entry ? tr(entry[0], entry[1]) : source || tr('未知来源', 'Unknown source');
}

function formatConfidence(value: number | undefined): string {
  if (value === undefined) return '';
  return value.toFixed(2);
}

function formatObserved(value: string | undefined): string {
  if (!value) return '';
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? value : parsed.toLocaleString();
}

function criticalityLabel(value: string, tr: Translate): string {
  switch (value.trim().toLowerCase()) {
    case 'critical':
      return tr('严重', 'Critical');
    case 'high':
      return tr('高', 'High');
    case 'medium':
      return tr('中', 'Medium');
    case 'low':
      return tr('低', 'Low');
    default:
      return value;
  }
}

function criticalityTone(value: string): 'default' | 'warning' | 'danger' | 'info' {
  switch (value.trim().toLowerCase()) {
    case 'critical':
      return 'danger';
    case 'high':
      return 'warning';
    case 'medium':
      return 'info';
    default:
      return 'default';
  }
}

function criticalityClass(value: string): string {
  switch (value.trim().toLowerCase()) {
    case 'critical':
      return 'text-danger';
    case 'high':
      return 'text-warn';
    default:
      return 'text-text-faint';
  }
}

function directionTitle(direction: string, tr: Translate): string {
  if (direction === 'upstream') return tr('原因链分析', 'Cause chain analysis');
  if (direction === 'both') return tr('双向链路分析', 'Bidirectional impact analysis');
  return tr('影响面分析', 'Impact analysis');
}

function edgeLabel(edge: ImpactGraphEdge, tr: Translate): string {
  const relation = relationLabel(edge.relationType, tr);
  if (!edge.propagates) return `${relation} · ${tr('结构', 'ctx')}`;
  if (edge.confidence !== undefined) return `${relation} · ${formatConfidence(edge.confidence)}`;
  if (edge.lowConfidence) return `${relation} · ${tr('待确认', 'low')}`;
  return relation;
}

function ImpactNodeCard({ data }: NodeProps) {
  const { tr } = useI18n();
  const { node, onOpen } = data as unknown as ImpactNodeData;
  const name = node.name || `CI #${node.ci_id}`;
  const model = node.model ? modelLabel(node.model, tr) : tr('未知模型', 'Unknown model');
  return (
    <div
      className={cn(
        'relative w-48 rounded-lg border bg-card px-2.5 py-2 text-start shadow-sm',
        node.role === 'start'
          ? 'border-accent ring-1 ring-accent/20'
          : node.role === 'context'
            ? 'border-dashed border-border bg-bg/60'
            : 'border-border',
      )}
    >
      <Handle type="target" position={Position.Left} className="!opacity-0" />
      <button
        type="button"
        aria-label={tr(`查看 ${name} 详情`, `View details for ${name}`)}
        onClick={() => onOpen(node)}
        className="nodrag nopan absolute inset-0 rounded-lg focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
      />
      <div className="pointer-events-none relative min-w-0">
        <div className="flex min-w-0 items-center gap-1">
          <span className="min-w-0 flex-1 truncate text-xs font-medium text-text" title={name}>
            {name}
          </span>
          {node.role === 'start' && (
            <Chip dense tone="accent">{tr('起点', 'Start')}</Chip>
          )}
          {node.role === 'context' && (
            <Chip dense title={tr('结构包含关系上溯得到的上下文，不计入受影响对象', 'Containment context only, not an affected object')}>
              {tr('上下文', 'Context')}
            </Chip>
          )}
        </div>
        <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10px] text-text-faint">
          <span className="min-w-0 max-w-full truncate" title={model}>{model}</span>
          <span className="font-mono">#{node.ci_id}</span>
          {node.role === 'affected' && (
            <span>{tr(`${node.distance} 跳`, `${node.distance} hop${node.distance === 1 ? '' : 's'}`)}</span>
          )}
          {node.criticality && (
            <span className={criticalityClass(node.criticality)}>
              {criticalityLabel(node.criticality, tr)}
            </span>
          )}
          {node.affected?.low_confidence && (
            <span className="inline-flex items-center gap-0.5 text-warn">
              <AlertTriangle size={10} aria-hidden="true" />
              {tr('待确认', 'Unconfirmed')}
            </span>
          )}
        </div>
      </div>
      <Handle type="source" position={Position.Right} className="!opacity-0" />
    </div>
  );
}

const nodeTypes = { impact: ImpactNodeCard };

function ImpactGraphCanvas({
  graph,
  onOpen,
  heightClass,
  testID,
  minFitZoom,
}: {
  graph: ImpactGraph;
  onOpen(node: ImpactPlacedNode): void;
  heightClass: string;
  testID: string;
  minFitZoom: number;
}) {
  const { tr } = useI18n();
  const canvasRef = useRef<HTMLDivElement>(null);
  const [instance, setInstance] = useState<ReactFlowInstance<FlowNode, Edge> | null>(null);
  const { flowNodes, flowEdges } = useMemo(() => {
    const flowNodes: FlowNode[] = graph.nodes.map((node) => {
      const name = node.name || `CI #${node.ci_id}`;
      const model = node.model ? modelLabel(node.model, tr) : tr('未知模型', 'Unknown model');
      return {
        id: String(node.ci_id),
        type: 'impact',
        position: { x: node.x, y: node.y },
        data: { node, onOpen },
        draggable: false,
        ariaLabel: `${name} · ${model} · #${node.ci_id}`,
        style: { pointerEvents: 'all' },
      };
    });
    const flowEdges: Edge[] = graph.edges.map((edge) => {
      const structural = !edge.propagates;
      const color = structural
        ? 'rgb(var(--text-faint))'
        : edge.lowConfidence
          ? 'rgb(var(--warn))'
          : 'rgb(var(--info))';
      return {
        id: edge.key,
        source: String(edge.source),
        target: String(edge.target),
        label: edgeLabel(edge, tr),
        markerEnd: { type: MarkerType.ArrowClosed, color },
        style: {
          stroke: color,
          strokeWidth: 1.7,
          strokeDasharray: structural ? '5 4' : edge.lowConfidence ? '7 4' : undefined,
        },
        labelStyle: { fontSize: 10, fill: color },
        labelBgStyle: { fill: 'rgb(var(--card))', opacity: 0.96 },
        data: { impact: edge },
      };
    });
    return { flowNodes, flowEdges };
  }, [graph, onOpen, tr]);

  useEffect(() => {
    if (!instance || !canvasRef.current) return;
    const reduceMotion =
      typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    const fit = () => {
      const element = canvasRef.current;
      if (!element) return;
      const rect = element.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0 || graph.nodes.length === 0) return;
      const padding = 16;
      const nodeWidth = 192;
      const nodeHeight = 88;
      const minX = Math.min(...graph.nodes.map((node) => node.x));
      const maxX = Math.max(...graph.nodes.map((node) => node.x + nodeWidth));
      const minY = Math.min(...graph.nodes.map((node) => node.y));
      const maxY = Math.max(...graph.nodes.map((node) => node.y + nodeHeight));
      const fitScale = Math.min(
        1,
        (rect.width - padding * 2) / Math.max(1, maxX - minX),
        (rect.height - padding * 2) / Math.max(1, maxY - minY),
      );
      const zoom = Math.max(minFitZoom, fitScale);
      const contentWidth = (maxX - minX) * zoom;
      const contentHeight = (maxY - minY) * zoom;
      const x = contentWidth <= rect.width - padding * 2
        ? (rect.width - contentWidth) / 2 - minX * zoom
        : padding - minX * zoom;
      const y = contentHeight <= rect.height - padding * 2
        ? (rect.height - contentHeight) / 2 - minY * zoom
        : padding - minY * zoom;
      if (typeof instance.setViewport === 'function') {
        void instance.setViewport({ x, y, zoom }, { duration: reduceMotion ? 0 : 180 });
        return;
      }
      void instance.fitView({
        padding: 0.16,
        minZoom: minFitZoom,
        maxZoom: 1,
        duration: reduceMotion ? 0 : 180,
      });
    };
    const frame = window.requestAnimationFrame(fit);
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(fit) : null;
    observer?.observe(canvasRef.current);
    return () => {
      window.cancelAnimationFrame(frame);
      observer?.disconnect();
    };
  }, [graph, instance, minFitZoom]);

  return (
    <div ref={canvasRef} className={heightClass} data-testid={testID}>
      <ReactFlow
        nodes={flowNodes}
        edges={flowEdges}
        nodeTypes={nodeTypes}
        fitView
        fitViewOptions={{ padding: 0.16, minZoom: minFitZoom, maxZoom: 1 }}
        minZoom={0.2}
        onInit={setInstance}
        nodesDraggable={false}
        nodesConnectable={false}
        elementsSelectable={false}
        proOptions={{ hideAttribution: true }}
      >
        <Background />
        <Controls showInteractive={false} />
      </ReactFlow>
    </div>
  );
}

function impactSignature(impact: ImpactResult): string {
  return [
    impact.start_ci_id,
    impact.direction,
    impact.counts.affected,
    impact.truncated,
    impact.filtered,
    impact.affected.map((item) => `${item.ci_id}:${item.distance}`).join(','),
  ].join('|');
}

export function ImpactCard({ impact }: { impact: ImpactResult }) {
  const { tr } = useI18n();
  const [collapsed, setCollapsed] = useState(false);
  const [maximized, setMaximized] = useState(false);
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set());
  const [peek, setPeek] = useState<{ id: number; typeID?: number } | null>(null);
  const lastSignature = useRef(impactSignature(impact));

  useEffect(() => {
    const next = impactSignature(impact);
    if (next === lastSignature.current) return;
    lastSignature.current = next;
    setExpanded(new Set());
  }, [impact]);

  const graph = useMemo(() => buildImpactGraph(impact), [impact]);
  const nodeByID = useMemo(
    () => new Map<number, ImpactNodeSummary>(impact.nodes.map((node) => [node.ci_id, node])),
    [impact.nodes],
  );
  const businessName = useMemo(() => {
    const names = new Map<number, string>();
    for (const service of impact.business_services) {
      names.set(service.ci_id, service.name || `CI #${service.ci_id}`);
    }
    return names;
  }, [impact.business_services]);
  const businessCounts = useMemo(() => {
    const counts = new Map<number, number>();
    let unassigned = 0;
    for (const item of impact.affected) {
      const ids = [...new Set(item.business_service_ci_ids)];
      if (ids.length === 0) {
        unassigned += 1;
        continue;
      }
      for (const id of ids) {
        counts.set(id, (counts.get(id) ?? 0) + 1);
        if (!businessName.has(id)) businessName.set(id, `CI #${id}`);
      }
    }
    return { counts, unassigned, order: [...businessName.keys()] };
  }, [businessName, impact.affected]);

  const openNode = useCallback((node: ImpactPlacedNode) => {
    setPeek({ id: node.ci_id, typeID: node.type_id });
  }, []);

  const nodeName = useCallback((id: number) => {
    const node = nodeByID.get(id);
    return node?.name || `CI #${id}`;
  }, [nodeByID]);

  const toggleRow = useCallback((ciID: number) => {
    setExpanded((previous) => {
      const next = new Set(previous);
      if (next.has(ciID)) next.delete(ciID);
      else next.add(ciID);
      return next;
    });
  }, []);

  const startLabel = impact.start_name || `CI #${impact.start_ci_id}`;
  const startModel = impact.start_model ? modelLabel(impact.start_model, tr) : '';
  const title = directionTitle(impact.direction, tr);
  const listed = impact.affected.slice(0, MAX_LISTED_AFFECTED);
  const remaining = impact.affected.length - listed.length;
  const hasWarnings = impact.truncated || impact.filtered || impact.counts.low_confidence > 0;
  const showMetaRow = hasWarnings || Boolean(impact.as_of);
  const emptyHint = impact.truncated
    ? tr('结果已截断，可提高 max_depth / max_nodes 后重试。', 'The result was truncated; retry with a larger max_depth / max_nodes.')
    : impact.filtered
      ? tr('部分节点或关系因权限不可见，结果可能不完整。', 'Some nodes or relations are hidden by permissions; the result may be incomplete.')
      : tr('当前关系图没有可传播的影响路径，可结合实例链路或双向分析核对。', 'No propagating impact path was found in the current graph; verify with lineage or both-direction analysis.');

  return (
    <section
      className="w-full min-w-0 overflow-hidden rounded-lg border border-border bg-bg/40 text-xs"
      data-testid="impact-card"
    >
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
        <GitBranch size={13} className="shrink-0 text-text-faint" aria-hidden="true" />
        <span className="font-medium text-text">{title}</span>
        <span
          className="min-w-0 max-w-full truncate text-[11px] text-text-muted"
          title={`${startLabel}${startModel ? ` · ${startModel}` : ''} · #${impact.start_ci_id}`}
        >
          {startLabel}
          {startModel && <span className="text-text-faint"> · {startModel}</span>}
          <span className="font-mono text-text-faint"> #{impact.start_ci_id}</span>
        </span>
        <span className="text-[11px] text-text-faint">
          {tr(`受影响 ${impact.counts.affected}`, `${impact.counts.affected} affected`)}
          {' · '}
          {tr(`深度 ${impact.depth_used}`, `depth ${impact.depth_used}`)}
        </span>
        {impact.truncated && (
          <Chip dense tone="warning">{tr('结果已截断', 'Truncated')}</Chip>
        )}
        {impact.filtered && (
          <Chip dense tone="info">
            {tr(`部分不可见 ${impact.filtered_count}`, `${impact.filtered_count} hidden`)}
          </Chip>
        )}
        {impact.counts.low_confidence > 0 && (
          <Chip dense tone="warning">
            {tr(`低置信度 ${impact.counts.low_confidence}`, `${impact.counts.low_confidence} low confidence`)}
          </Chip>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <button
            type="button"
            onClick={() => setMaximized(true)}
            aria-label={tr('放大影响链路', 'Enlarge impact chain')}
            className="grid size-6 place-items-center rounded text-text-faint hover:bg-bg/60 hover:text-text focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
          >
            <Maximize2 size={14} />
          </button>
          <button
            type="button"
            onClick={() => setCollapsed((value) => !value)}
            aria-label={
              collapsed
                ? tr('展开影响链路', 'Expand impact chain')
                : tr('收起影响链路', 'Collapse impact chain')
            }
            className="grid size-6 place-items-center rounded text-text-faint hover:bg-bg/60 hover:text-text focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
          >
            {collapsed ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
          </button>
        </div>
      </div>

      {!collapsed && (
        <>
          {showMetaRow && (
            <div className="flex flex-wrap items-center gap-1.5 border-b border-border px-3 py-1.5 text-[11px] text-text-muted">
              {impact.truncated && impact.truncated_levels.length > 0 && (
                <span>
                  {tr(
                    `截断层：第 ${impact.truncated_levels.join('、')} 层`,
                    `Truncated levels: ${impact.truncated_levels.join(', ')}`,
                  )}
                </span>
              )}
              {impact.filtered && (
                <span>
                  {tr(
                    '部分节点或关系因权限被过滤。',
                    'Some nodes or relations were filtered by permissions.',
                  )}
                </span>
              )}
              {impact.counts.low_confidence > 0 && (
                <span>
                  {tr(
                    '低置信度路径需要结合证据来源确认。',
                    'Low-confidence paths should be confirmed against their evidence source.',
                  )}
                </span>
              )}
              {impact.as_of && (
                <span className="text-text-faint">
                  {tr('截至', 'As of')} {formatObserved(impact.as_of)}
                </span>
              )}
            </div>
          )}

          {impact.affected.length === 0 ? (
            <EmptyState
              icon={GitBranch}
              title={tr('未发现受影响对象', 'No affected objects')}
              hint={emptyHint}
              className="flex min-h-36 flex-col items-center justify-center gap-2 px-4 py-6 text-center"
            />
          ) : (
            <>
              {(businessCounts.order.length > 0 || businessCounts.unassigned > 0) && (
                <div className="flex flex-wrap items-center gap-1.5 border-b border-border px-3 py-2">
                  <span className="text-[11px] text-text-muted">{tr('业务服务', 'Business services')}</span>
                  {businessCounts.order.map((id) => (
                    <Chip key={id} dense tone="info" title={businessName.get(id)}>
                      {businessName.get(id)}
                      <span className="ml-1 tabular-nums text-text-faint">
                        {businessCounts.counts.get(id) ?? 0}
                      </span>
                    </Chip>
                  ))}
                  {businessCounts.unassigned > 0 && (
                    <Chip dense title={tr('未关联业务服务的受影响对象', 'Affected objects without a business service')}>
                      {tr('未归属', 'Unassigned')} {businessCounts.unassigned}
                    </Chip>
                  )}
                </div>
              )}

              <ImpactGraphCanvas
                graph={graph}
                onOpen={openNode}
                heightClass="h-72 w-full"
                testID="impact-graph-canvas"
                minFitZoom={0.7}
              />
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-border/60 px-3 py-1.5 text-[10px] text-text-faint">
                <span>{tr('实线：故障传播', 'Solid: propagation')}</span>
                <span>{tr('虚线：结构上下文或待确认', 'Dashed: structural context or unconfirmed')}</span>
                <span>{tr('可拖动或放大查看完整链路', 'Drag or enlarge to view the full chain')}</span>
              </div>

              <div className="border-t border-border">
                <div className="flex items-center gap-2 px-3 py-2">
                  <span className="text-[11px] font-medium text-text-muted">
                    {tr('受影响对象', 'Affected objects')}
                  </span>
                  <span className="text-[10px] text-text-faint">{impact.affected.length}</span>
                </div>
                <ul className="divide-y divide-border border-t border-border/60">
                  {listed.map((item) => (
                    <AffectedRow
                      key={item.ci_id}
                      item={item}
                      expanded={expanded.has(item.ci_id)}
                      businessName={businessName}
                      nodeName={nodeName}
                      onToggle={() => toggleRow(item.ci_id)}
                      onOpen={() => {
                        const node = nodeByID.get(item.ci_id);
                        setPeek({ id: item.ci_id, typeID: node?.type_id });
                      }}
                    />
                  ))}
                </ul>
                {remaining > 0 && (
                  <p className="border-t border-border/60 px-3 py-2 text-[11px] text-text-faint">
                    {tr(
                      `还有 ${remaining} 个受影响对象，完整结果请查看放大视图或工具数据。`,
                      `${remaining} more affected objects; open the enlarged view or tool data for the full result.`,
                    )}
                  </p>
                )}
              </div>
            </>
          )}
        </>
      )}

      <Modal
        open={maximized}
        onClose={() => setMaximized(false)}
        title={title}
        size="xl"
      >
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2 text-[11px] text-text-faint">
            <span>
              {tr(`受影响 ${impact.counts.affected}`, `${impact.counts.affected} affected`)}
              {' · '}
              {tr(`深度 ${impact.depth_used}`, `depth ${impact.depth_used}`)}
            </span>
            {impact.truncated && (
              <Chip dense tone="warning">{tr('结果已截断', 'Truncated')}</Chip>
            )}
            {impact.filtered && (
              <Chip dense tone="info">
                {tr(`部分不可见 ${impact.filtered_count}`, `${impact.filtered_count} hidden`)}
              </Chip>
            )}
            {impact.counts.low_confidence > 0 && (
              <Chip dense tone="warning">
                {tr(`低置信度 ${impact.counts.low_confidence}`, `${impact.counts.low_confidence} low confidence`)}
              </Chip>
            )}
            <span>
              {tr(
                '实线：故障传播 · 虚线：结构上下文或待确认',
                'Solid: propagation · Dashed: structural context or unconfirmed',
              )}
            </span>
          </div>
          <ImpactGraphCanvas
            graph={graph}
            onOpen={openNode}
            heightClass="h-[68vh] min-h-[420px] w-full"
            testID="impact-graph-modal-canvas"
            minFitZoom={0.3}
          />
        </div>
      </Modal>

      {peek && (
        <InstanceDetailPeek
          instanceID={peek.id}
          typeID={peek.typeID}
          onClose={() => setPeek(null)}
        />
      )}
    </section>
  );
}

function AffectedRow({
  item,
  expanded,
  businessName,
  nodeName,
  onToggle,
  onOpen,
}: {
  item: ImpactAffected;
  expanded: boolean;
  businessName: Map<number, string>;
  nodeName(id: number): string;
  onToggle(): void;
  onOpen(): void;
}) {
  const { tr } = useI18n();
  const name = item.name || `CI #${item.ci_id}`;
  const model = item.model ? modelLabel(item.model, tr) : tr('未知模型', 'Unknown model');
  const services = item.business_service_ci_ids.map(
    (id) => businessName.get(id) ?? `CI #${id}`,
  );

  return (
    <li>
      <div className="flex items-start gap-2 px-3 py-2">
        <button
          type="button"
          onClick={onOpen}
          aria-label={tr(`查看 ${name} 详情`, `View details for ${name}`)}
          className="min-w-0 flex-1 rounded text-start focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
        >
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <span className="min-w-0 max-w-full truncate font-medium text-text" title={name}>
              {name}
            </span>
            <span className="font-mono text-[10px] text-text-faint">#{item.ci_id}</span>
            {item.criticality && (
              <Chip dense tone={criticalityTone(item.criticality)}>
                {criticalityLabel(item.criticality, tr)}
              </Chip>
            )}
            {item.low_confidence && (
              <Chip dense tone="warning">{tr('低置信度', 'Low confidence')}</Chip>
            )}
          </div>
          <div className="mt-1 flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11px] text-text-muted">
            <span>{model}</span>
            <span className="text-text-faint">·</span>
            <span>{tr(`距离 ${item.distance} 跳`, `Distance ${item.distance}`)}</span>
            {item.confidence !== undefined && (
              <>
                <span className="text-text-faint">·</span>
                <span>
                  {tr('置信度', 'Confidence')} {formatConfidence(item.confidence)}
                </span>
              </>
            )}
            {services.length > 0 && (
              <>
                <span className="text-text-faint">·</span>
                <span className="min-w-0 truncate" title={services.join(' / ')}>
                  {services.join(' / ')}
                </span>
              </>
            )}
          </div>
        </button>
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={expanded}
          aria-label={
            expanded
              ? tr(`收起 ${name} 的证据`, `Collapse evidence for ${name}`)
              : tr(`展开 ${name} 的证据`, `Expand evidence for ${name}`)
          }
          className="grid size-6 shrink-0 place-items-center rounded text-text-faint hover:bg-bg/60 hover:text-text focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
        >
          {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </button>
      </div>
      {expanded && (
        <div className="border-t border-border/60 bg-bg/30 px-3 pb-2 pt-2" data-testid={`impact-evidence-${item.ci_id}`}>
          {item.paths.length === 0 ? (
            <p className="text-[11px] text-text-faint">{tr('无路径证据', 'No path evidence')}</p>
          ) : (
            item.paths.map((path, pathIndex) => (
              <div
                key={`${item.ci_id}-path-${pathIndex}`}
                className={pathIndex > 0 ? 'mt-2 border-t border-border/50 pt-2' : ''}
              >
                <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="font-medium text-text-muted">
                    {tr(`路径 ${pathIndex + 1}`, `Path ${pathIndex + 1}`)}
                  </span>
                  {path.confidence !== undefined && (
                    <span className="text-text-faint">
                      {tr('置信度', 'Confidence')} {formatConfidence(path.confidence)}
                    </span>
                  )}
                  {path.low_confidence && (
                    <Chip dense tone="warning">{tr('待确认', 'Unconfirmed')}</Chip>
                  )}
                </div>
                <div className="mt-1 break-words text-[11px] text-text-muted">
                  {path.nodes.map((id) => nodeName(id)).join(' → ')}
                </div>
                {path.edges.length > 0 && (
                  <ul className="mt-1.5 space-y-1">
                    {path.edges.map((edge, edgeIndex) => (
                      <li
                        key={`${edge.relation_id ?? edge.relation_type}-${edgeIndex}`}
                        className="rounded border border-border/60 bg-card/60 px-2 py-1"
                      >
                        <div className="flex min-w-0 flex-wrap items-center gap-1 text-[11px]">
                          <span className="min-w-0 break-words text-text-muted">
                            {nodeName(path.nodes[edgeIndex])} → {nodeName(path.nodes[edgeIndex + 1])}
                          </span>
                          <Chip dense tone={edge.propagates ? 'default' : 'warning'}>
                            {relationLabel(edge.relation_type, tr)}
                          </Chip>
                          <Chip dense tone={edge.propagates ? 'default' : 'warning'}>
                            {edge.propagates
                              ? tr('传播', 'Propagation')
                              : tr('结构上下文', 'Structural context')}
                          </Chip>
                          <span className="text-text-faint">
                            {tr('来源', 'Source')} {evidenceLabel(edge.evidence_source ?? '', tr)}
                          </span>
                          <span className={edge.confidence === undefined ? 'text-warn' : 'text-text-faint'}>
                            {edge.confidence === undefined
                              ? tr('置信度未知', 'Confidence unknown')
                              : `${tr('置信度', 'Confidence')} ${formatConfidence(edge.confidence)}`}
                          </span>
                          {edge.observed_at && (
                            <span className="text-text-faint">
                              {tr('观测于', 'Observed')} {formatObserved(edge.observed_at)}
                            </span>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            ))
          )}
        </div>
      )}
    </li>
  );
}
