import { useEffect, useState } from 'react';
import { Boxes, ChevronRight, Database, Loader2, RefreshCw, Type, X } from 'lucide-react';
import { useNavigate } from 'react-router-dom';

import { Button } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { listTypeAttributes, type CIType, type ModelRelation, type TypeAttribute } from '../../api/citype';
import { describeError } from '../../api/http';
import { ModelDocumentation } from '../ModelDocumentation';
import { ATTRIBUTE_TYPE_META, attributeDisplayType } from '../../lib/attribute-type';
import { normalizeLayer } from '../../lib/ci-layers';
import { cardinalityLabel, relationEdgeLabel } from '../../lib/relation';
import { CMDBIcon } from '../CMDBIcon';
import { LayerChip } from '../LayerChip';

// The peek card a model node opens on the relation canvas.
//
// The graph stays visible, the node keeps its highlight, and the card lists the
// model's attributes in binding order. The two footer actions are the two
// places an operator goes next: the model's instances, or its configuration.
// This is a preview, not a second editor.

type ModelRelationEntry = {
  key: string;
  other: CIType;
  relationType: ModelRelation['parent']['relation_type'];
  constraint: string;
};

const RELATION_FALLBACK_COLOR = '#94a3b8';

function relationEntriestFor(
  model: CIType,
  relations: ModelRelation[],
  direction: 'outgoing' | 'incoming',
): ModelRelationEntry[] {
  const seen = new Set<string>();
  const out: ModelRelationEntry[] = [];
  for (const relation of relations) {
    const matches = direction === 'outgoing'
      ? relation.parent.type.id === model.id
      : relation.child.type.id === model.id;
    if (!matches) continue;
    const other = direction === 'outgoing' ? relation.child.type : relation.parent.type;
    const relationType = relation.parent.relation_type;
    const key = `${direction}:${other.id}:${relationType?.id ?? 0}:${relation.parent.constraint}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ key, other, relationType, constraint: relation.parent.constraint });
  }
  return out.sort((left, right) =>
    (left.other.alias || left.other.name).localeCompare(right.other.alias || right.other.name) ||
    (left.relationType?.name ?? '').localeCompare(right.relationType?.name ?? ''));
}

function RelationGroup({
  title,
  count,
  entries,
  direction,
  onSelectNode,
}: {
  title: string;
  count: number;
  entries: ModelRelationEntry[];
  direction: 'outgoing' | 'incoming';
  onSelectNode?(id: number): void;
}) {
  const { tr } = useI18n();
  return (
    <section aria-label={title}>
      <h4 className="mb-1 flex items-center gap-1.5 text-[10px] font-medium text-text-faint">
        {title}
        <span className="rounded-full bg-bg px-1.5 py-0.5 text-[10px] leading-none text-text-muted">{count}</span>
      </h4>
      <ul className="space-y-1">
        {entries.map((entry) => {
          const label = entry.other.alias || entry.other.name;
          const color = entry.relationType?.color?.trim() || RELATION_FALLBACK_COLOR;
          const cardinality = cardinalityLabel(entry.constraint);
          const relationName = entry.relationType?.name || tr('关系', 'Relation');
          return (
            <li key={entry.key}>
              <button
                type="button"
                disabled={!onSelectNode}
                onClick={() => onSelectNode?.(entry.other.id)}
                aria-label={tr(`查看关联模型 ${label}`, `View related model ${label}`)}
                title={relationEdgeLabel(relationName, cardinality)}
                className="group flex w-full items-start gap-2 rounded-lg border border-border/60 bg-card px-2 py-1.5 text-start transition-colors hover:border-indigo-500/40 hover:bg-indigo-500/5 focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-indigo-500 disabled:cursor-default"
              >
                <span
                  className="mt-0.5 shrink-0 font-mono text-[11px] font-medium"
                  style={{ color }}
                  aria-hidden="true"
                >
                  {direction === 'outgoing' ? '→' : '←'}
                </span>
                <span className="min-w-0 flex-1">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="truncate text-xs font-medium text-text">{label}</span>
                    {onSelectNode && (
                      <ChevronRight
                        size={11}
                        className="ms-auto shrink-0 text-text-faint opacity-0 transition-opacity group-hover:opacity-100"
                        aria-hidden="true"
                      />
                    )}
                  </span>
                  <span className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5 text-[10px] text-text-muted">
                    <span
                      className="rounded border px-1 py-px"
                      style={{ borderColor: color, color }}
                    >
                      {relationName}
                    </span>
                    {cardinality && <span className="font-mono">{cardinality}</span>}
                    <span className="truncate font-mono text-text-faint">{entry.other.name}</span>
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

export function ModelNodeCard({
  model,
  relations = [],
  raised = false,
  onSelectNode,
  onClose,
}: {
  model: CIType;
  relations?: ModelRelation[];
  /** Leave room for the fullscreen exit button above the card. */
  raised?: boolean;
  onSelectNode?(id: number): void;
  onClose(): void;
}) {
  const { tr } = useI18n();
  const navigate = useNavigate();
  const [attributes, setAttributes] = useState<TypeAttribute[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  const outgoing = relationEntriestFor(model, relations, 'outgoing');
  const incoming = relationEntriestFor(model, relations, 'incoming');

  useEffect(() => {
    let live = true;
    setLoading(true);
    setError(null);
    void listTypeAttributes(model.name)
      .then((got) => {
        if (!live) return;
        setAttributes([...(got.attributes ?? [])].sort((left, right) => left.order - right.order));
      })
      .catch((caught) => {
        if (live) setError(describeError(caught, tr('无法读取模型属性', 'Could not load model attributes')));
      })
      .finally(() => live && setLoading(false));
    return () => {
      live = false;
    };
  }, [model.name, retry, tr]);

  return (
    <aside
      aria-label={tr('模型详情', 'Model details')}
      className={cn(
        'absolute end-3 z-20 flex w-[min(22rem,calc(100%-1.5rem))] flex-col overflow-hidden rounded-xl border border-border bg-card shadow-xl',
        raised ? 'top-14 max-h-[calc(100%-4.25rem)]' : 'top-3 max-h-[calc(100%-1.5rem)]',
      )}
    >
      <div className="flex items-center gap-2 border-b border-border/60 bg-card/95 px-3 py-2.5">
        <CMDBIcon value={model.icon} size={18} label={model.alias || model.name} />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-1.5">
            <LayerChip layer={normalizeLayer(model.layer)} />
            <h3 className="truncate text-xs font-semibold text-text" title={model.alias || model.name}>
              {model.alias || model.name}
            </h3>
          </div>
          <p className="truncate text-[10px] text-text-faint" title={model.name}>
            {model.name}
            {model.unique_key ? ` · ${model.unique_key}` : ''}
          </p>
        </div>
        <button
          type="button"
          onClick={onClose}
          aria-label={tr('关闭模型详情', 'Close model details')}
          title={tr('关闭', 'Close')}
          className="inline-flex size-6 shrink-0 items-center justify-center rounded text-text-faint hover:bg-card hover:text-text focus-visible:outline focus-visible:outline-2 focus-visible:outline-indigo-500"
        >
          <X size={13} aria-hidden="true" />
        </button>
      </div>

      <div className="min-h-0 overflow-y-auto">
        <ModelDocumentation
          className="border-b border-border/40 px-3 py-2"
          compact
          definition={model.definition}
          description={model.description}
        />

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border/40 px-3 py-2 text-[11px]">
          <span className="text-text-muted">
            <span className="text-text-faint">{tr('唯一键', 'Unique key')}</span>{' '}
            <span className="font-mono text-text">{model.unique_key || '—'}</span>
          </span>
          <span className="text-text-muted">
            <span className="text-text-faint">{tr('关系', 'Relations')}</span>{' '}
            <span className="text-text">
              {tr(`出向 ${outgoing.length} · 入向 ${incoming.length}`, `Out ${outgoing.length} · In ${incoming.length}`)}
            </span>
          </span>
        </div>

        <div className="border-b border-border/40 px-3 py-2">
          {outgoing.length === 0 && incoming.length === 0 ? (
            <p className="py-1 text-center text-xs text-text-muted">
              {tr('暂无上下游关系', 'No upstream or downstream relations')}
            </p>
          ) : (
            <div className="space-y-2">
              {outgoing.length > 0 && (
                <RelationGroup
                  title={tr('出向关系', 'Outgoing relations')}
                  count={outgoing.length}
                  entries={outgoing}
                  direction="outgoing"
                  onSelectNode={onSelectNode}
                />
              )}
              {incoming.length > 0 && (
                <RelationGroup
                  title={tr('入向关系', 'Incoming relations')}
                  count={incoming.length}
                  entries={incoming}
                  direction="incoming"
                  onSelectNode={onSelectNode}
                />
              )}
            </div>
          )}
        </div>

        <div className="flex items-center gap-2 border-b border-border/40 px-3 py-1.5">
          <span className="text-[10px] font-medium text-text-faint">{tr('属性', 'Attributes')}</span>
          <span className="rounded-full bg-bg px-1.5 py-0.5 text-[10px] leading-none text-text-muted">
            {loading ? '…' : attributes.length}
          </span>
        </div>

        <div className="px-3 py-1">
          {loading ? (
            <p className="flex items-center justify-center gap-1.5 py-6 text-xs text-text-muted">
              <Loader2 size={12} className="animate-spin" aria-hidden="true" />
              {tr('加载中…', 'Loading…')}
            </p>
          ) : error ? (
            <div role="alert" className="flex flex-col items-center gap-2 py-4 text-center text-xs text-red-600 dark:text-red-300">
              <span className="break-words">{error}</span>
              <Button variant="ghost" size="sm" type="button" onClick={() => setRetry((value) => value + 1)}>
                <RefreshCw size={12} aria-hidden="true" />
                {tr('重试', 'Retry')}
              </Button>
            </div>
          ) : attributes.length === 0 ? (
            <p className="py-4 text-center text-xs text-text-muted">
              {tr('该模型还没有属性', 'This model has no attributes yet')}
            </p>
          ) : (
            <ul>
              {attributes.map((attribute) => {
                const displayType = attributeDisplayType(attribute);
                const meta = displayType ? ATTRIBUTE_TYPE_META[displayType] : null;
                const Icon = meta?.icon ?? Type;
                return (
                  <li
                    key={attribute.id}
                    className="flex items-center gap-2 border-b border-border/40 py-1.5 text-xs last:border-0"
                  >
                    <Icon size={12} className="shrink-0 text-text-faint" aria-hidden="true" />
                    <span
                      className="min-w-0 flex-1 truncate text-text"
                      title={`${attribute.alias || attribute.name} (${attribute.name})`}
                    >
                      {attribute.alias || attribute.name}
                    </span>
                    <span className="shrink-0 text-[10px] text-text-faint">
                      {meta ? tr(meta.label[0], meta.label[1]) : attribute.value_type}
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2 border-t border-border/60 p-2">
        <Button
          variant="outline"
          size="sm"
          type="button"
          onClick={() => navigate(`/cmdb/instances?type=${encodeURIComponent(model.name)}`)}
          className="inline-flex items-center justify-center gap-1.5"
        >
          <Database size={12} aria-hidden="true" />
          {tr('资源数据', 'Resources')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          type="button"
          onClick={() => navigate(`/cmdb/models/${model.id}?tab=attributes`)}
          className="inline-flex items-center justify-center gap-1.5"
        >
          <Boxes size={12} aria-hidden="true" />
          {tr('模型配置', 'Model config')}
        </Button>
      </div>
    </aside>
  );
}
