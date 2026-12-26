import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui';
import { Card } from '@/components/ui/Card';
import { Chip } from '@/components/ui/Chip';
import { Hint } from '@/components/ui/Tooltip';
import { Input } from '@/components/ui/Input';
import { Label } from '@/components/ui/Label';
import { PageHeader } from '@/components/ui/PageHeader';
import { Select } from '@/components/ui/Select';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { useI18n } from '@/i18n/locale';
import { openAssistant } from '@/lib/assistantIntent';
import { usePermissions } from '@/store/me';
import { cn } from '@/lib/cn';
import { RELATION_CONSTRAINTS, relationConstraintLabel } from '../lib/relation';

import { describeError } from '../api/http';
import {
  deleteRelationById,
  listCITypes,
  listRelations,
  listTypeAttributes,
  saveRelation,
  type CIType,
  type ModelRelation,
  type TypeAttribute,
} from '../api/citype';
import { listRelationTypes, type RelationType } from '../api/relationtype';
import { CMDBIcon } from '../components/CMDBIcon';
import { LayerChip } from '../components/LayerChip';
import { normalizeLayer } from '../lib/ci-layers';
import { AIActionButton } from '../components/AIActionButton';
import { FormAssistDialog } from '../components/FormAssistDialog';
import { DataTable, type Column } from '../components/DataTable';
import { useToast } from '../components/Toast';
import { RelationAttributePairs, type AttributePair } from '../components/RelationAttributePairs';
import { explainModelRelationPrompt } from '../lib/aiPrompts';
import { useCMDBAssistantFacts } from '../lib/assistantFacts';

// 模型关系 — every parent → child pair in the estate, in one table.
//
// THE PAIR IS THE ROW. A relation is one edge, so the parent and the child are
// both columns rather than a nested tree: a tree would hide the fact that some
// models have many parents and others have none.
//
// CREATION IS ALSO HERE, with both sides explicit. The model detail page keeps
// its one-sided "add child/parent" flow; this page is for an operator who is
// thinking about the graph rather than one model.


export default function ModelRelationsPage() {
  const { tr, locale } = useI18n();
  const { isAdmin } = usePermissions();
  const toast = useToast();
  const { confirmAction, dialog } = useDialogs();

  const [rows, setRows] = useState<ModelRelation[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  const [creating, setCreating] = useState(false);
  const [createAssist, setCreateAssist] = useState(false);
  const [editing, setEditing] = useState<ModelRelation | null>(null);
  const [models, setModels] = useState<CIType[]>([]);
  const [relationTypes, setRelationTypes] = useState<RelationType[]>([]);
  const [formLoading, setFormLoading] = useState(false);

  useCMDBAssistantFacts({ query, relation_count: rows.length });

  const load = useCallback(
    async (quiet = false) => {
      if (quiet) setRefreshing(true);
      else setLoading(true);
      setErr(null);
      try {
        setRows(await listRelations());
      } catch (error) {
        setErr(describeError(error, tr('无法读取模型关系', 'Could not load the model relations')));
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [tr],
  );

  useEffect(() => {
    void load();
  }, [load]);

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) return rows;
    return rows.filter((row) => {
      const source = `${row.parent.type.alias} ${row.parent.type.name}`.toLowerCase();
      const target = `${row.child.type.alias} ${row.child.type.name}`.toLowerCase();
      const relation = `${row.child.relation_type.name ?? ''} ${row.child.relation_type.id ?? ''}`.toLowerCase();
      return source.includes(needle) || target.includes(needle) || relation.includes(needle);
    });
  }, [rows, query]);

  const adminTip = isAdmin ? undefined : tr('需要管理员权限', 'Administrator role required');

  const remove = async (row: ModelRelation) => {
    const parent = row.parent.type.alias || row.parent.type.name;
    const child = row.child.type.alias || row.child.type.name;
    const ok = await confirmAction(
      tr(
        `删除「${parent} → ${child}」这条模型关系？已经存在的实例关系（关联关系）会保留，但不再受这条模型规则约束，层级树也不会再从它展开。`,
        `Delete the model relation “${parent} → ${child}”? Existing instance relations are kept, but no longer follow this model rule, and the hierarchy no longer expands through it.`,
      ),
    );
    if (!ok) return;
    try {
      await deleteRelationById(row.id);
      toast.success(tr('已删除', 'Deleted'));
      await load(true);
    } catch (error) {
      toast.error(describeError(error, tr('删除失败', 'Delete failed')));
    }
  };

  const loadFormLookups = async () => {
    const [gotModels, gotTypes] = await Promise.all([
      listCITypes(),
      listRelationTypes({ includeDeprecated: false }),
    ]);
    setModels(gotModels);
    setRelationTypes(gotTypes);
    return { models: gotModels, relationTypes: gotTypes };
  };

  const openCreate = async () => {
    setFormLoading(true);
    try {
      await loadFormLookups();
      setCreateAssist(false);
      setCreating(true);
    } catch (error) {
      toast.error(describeError(error, tr('无法打开新建关系', 'Could not open the relation form')));
    } finally {
      setFormLoading(false);
    }
  };

  const openEdit = async (row: ModelRelation) => {
    setFormLoading(true);
    try {
      await loadFormLookups();
      setEditing(row);
    } catch (error) {
      toast.error(describeError(error, tr('无法打开编辑关系', 'Could not open the relation editor')));
    } finally {
      setFormLoading(false);
    }
  };

  const openAssist = async () => {
    setFormLoading(true);
    try {
      const lookups = await loadFormLookups();
      // A model relation needs a relation type; without one the AI would only
      // return an error after a round trip.
      if (lookups.relationTypes.length === 0) {
        toast.info(tr('请先创建至少一个关系类型，再让 AI 建议模型关系。', 'Create at least one relation type before asking AI for a model relation.'));
        return;
      }
      setCreateAssist(true);
      setCreating(true);
    } catch (error) {
      toast.error(describeError(error, tr('无法打开 AI 建议', 'Could not open the AI suggestion')));
    } finally {
      setFormLoading(false);
    }
  };

  // The icon is the model's own stored glyph. The accessible name stays the
  // alias, so the extra identifier line does not turn the link into "主机 host".
  const modelLink = (model: ModelRelation['parent']['type']) => (
    <Link
      to={`/cmdb/models/${model.id}`}
      aria-label={model.alias || model.name}
      className="flex min-w-0 items-center gap-2 rounded-md text-text hover:text-indigo-400 focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-indigo-500"
    >
      <CMDBIcon value={model.icon} size={16} label={model.alias || model.name} />
      <span className="min-w-0">
        <span className="flex min-w-0 items-center gap-1">
          <span className="truncate text-xs font-medium">{model.alias || model.name}</span>
          <LayerChip layer={normalizeLayer(model.layer)} />
        </span>
        <span className="block truncate font-mono text-[10px] text-text-faint">{model.name}</span>
      </span>
    </Link>
  );

  // The mapping is positional; both ends of the list response carry the pair.
  // Show the attribute names (two at most) instead of a bare count, and fall
  // back to the count when an attribute has since been deleted.
  const mappingText = (row: ModelRelation): { text: string; count: number } => {
    const parentIDs = row.child.parent_attr_ids?.length ? row.child.parent_attr_ids : row.parent.parent_attr_ids;
    const childIDs = row.child.child_attr_ids?.length ? row.child.child_attr_ids : row.parent.child_attr_ids;
    const count = Math.max(parentIDs?.length ?? 0, childIDs?.length ?? 0);
    const pairs = (parentIDs ?? []).slice(0, 2).map((id, index) => {
      const source = row.parent.attributes.find((attribute) => attribute.id === id);
      const target = row.child.attributes.find((attribute) => attribute.id === childIDs?.[index]);
      const name = (attribute?: TypeAttribute) => (attribute ? attribute.alias || attribute.name : '');
      const left = name(source);
      const right = name(target);
      return left && right ? `${left} → ${right}` : '';
    }).filter(Boolean);
    return {
      count,
      text: pairs.length ? pairs.join('，') : count ? tr(`${count} 组`, `${count} pairs`) : '',
    };
  };

  const columns: Column<ModelRelation>[] = [
    {
      key: 'parent',
      header: tr('源 CI 类型', 'Source CI type'),
      width: 'min-w-40',
      cell: (row) => modelLink(row.parent.type),
    },
    {
      key: 'child',
      header: tr('目标 CI 类型', 'Target CI type'),
      width: 'min-w-40',
      cell: (row) => modelLink(row.child.type),
    },
    {
      key: 'type',
      header: tr('关系类型', 'Relation type'),
      width: 'min-w-28',
      cell: (row) => (
        <span className="flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="h-2 w-2 shrink-0 rounded-full border border-border"
            style={{ backgroundColor: row.child.relation_type.color || 'transparent' }}
          />
          <span className="truncate text-xs text-text-muted">{row.child.relation_type.name || row.child.relation_type.id}</span>
        </span>
      ),
    },
    {
      key: 'constraint',
      header: tr('关系约束', 'Constraint'),
      width: 'min-w-24',
      cell: (row) => <Chip>{relationConstraintLabel(row.child.constraint, tr) || '—'}</Chip>,
    },
    {
      key: 'mapping',
      header: tr('属性关联', 'Attribute association'),
      width: 'w-full',
      cell: (row) => {
        const mapping = mappingText(row);
        if (!mapping.count) return <span className="text-text-faint">—</span>;
        return (
          <span className="block max-w-[28rem] truncate text-[11px] text-text-muted" title={mapping.text}>
            {mapping.text}
          </span>
        );
      },
    },
  ];

  return (
    <div className="flex h-full min-h-0 w-full min-w-0 flex-col">
      <PageHeader
        title={tr('模型关系', 'Model relations')}
        subtitle={tr(
          '源 CI 类型 → 目标 CI 类型（父 → 子）。资源层级的树按这张表展开。',
          'Source CI type → target CI type (parent → child). The hierarchy tree is built from this table.',
        )}
        actions={
          <div className="flex items-center gap-2">
            <AIActionButton
              zh="AI 建议关系"
              en="AI suggest relation"
              onClick={() => void openAssist()}
              disabled={!isAdmin || formLoading}
            />
            <Hint content={adminTip}>
              <Button
                variant="primary"
                size="sm"
                type="button"
                onClick={() => void openCreate()}
                disabled={!isAdmin || formLoading}
                className="inline-flex items-center gap-1.5"
              >
                <Plus size={12} aria-hidden="true" />
                {tr('新增关系', 'New relation')}
              </Button>
            </Hint>
            <Button
              variant="outline"
              size="sm"
              type="button"
              onClick={() => void load(true)}
              disabled={loading || refreshing}
              className="inline-flex items-center gap-1.5"
            >
              <RefreshCw size={12} className={cn(refreshing && 'animate-spin')} aria-hidden="true" />
              {tr('刷新', 'Refresh')}
            </Button>
          </div>
        }
        extra={
          <div className="flex flex-wrap items-center gap-3">
            <Input
              type="search"
              aria-label={tr('搜索模型关系', 'Search relations')}
              placeholder={tr('按源类型、目标类型或关联类型筛选', 'Filter by source, target or relation type')}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              className="w-64"
            />
            <p className="text-[11px] text-text-faint">
              {tr('源、目标与关联类型在这里直接选择。', 'Choose the source, target and relation type directly here.')}
            </p>
          </div>
        }
      />

      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto p-6">
        <Card>
          <div className="cmdb-relation-table">
          <DataTable
            columns={columns}
            rows={visible}
            rowKey={(row) => row.id}
            loading={loading}
            error={err}
            onRetry={() => void load()}
            storageKey="model-relations-all"
            empty={
              rows.length === 0
                ? tr('还没有模型关系。新建一条开始。', 'No model relations yet. Create one to start.')
                : tr('没有匹配的关系', 'No relation matches that')
            }
            actions={(row) => (
              <>
                <AIActionButton
                  iconOnly
                  zh="AI 解读模型关系"
                  en="AI explain model relation"
                  onClick={() =>
                    openAssistant({
                      prompt: explainModelRelationPrompt(
                        {
                          source: `${row.parent.type.alias || row.parent.type.name} (${row.parent.type.name})`,
                          target: `${row.child.type.alias || row.child.type.name} (${row.child.type.name})`,
                          relationType: row.child.relation_type.name || String(row.child.relation_type.id ?? ''),
                          constraint: relationConstraintLabel(row.child.constraint, tr),
                          mapping: mappingText(row).text,
                        },
                        locale,
                      ),
                    })
                  }
                />
                <Hint content={adminTip}>
                  <Button
                    variant="plain"
                    size="sm"
                    type="button"
                    onClick={() => void openEdit(row)}
                    disabled={!isAdmin || formLoading}
                    aria-label={tr(`编辑 ${row.parent.type.name} → ${row.child.type.name}`, `Edit ${row.parent.type.name} → ${row.child.type.name}`)}
                    title={tr(`编辑 ${row.parent.type.name} → ${row.child.type.name}`, `Edit ${row.parent.type.name} → ${row.child.type.name}`)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md p-0 text-text-faint hover:bg-card hover:text-text"
                  >
                    <Pencil size={13} aria-hidden="true" />
                  </Button>
                </Hint>
                <Hint content={adminTip}>
                <Button
                  variant="plain"
                  size="sm"
                  type="button"
                  onClick={() => void remove(row)}
                  disabled={!isAdmin}
                  aria-label={tr(`删除 ${row.parent.type.name} → ${row.child.type.name}`, `Delete ${row.parent.type.name} → ${row.child.type.name}`)}
                  title={tr(`删除 ${row.parent.type.name} → ${row.child.type.name}`, `Delete ${row.parent.type.name} → ${row.child.type.name}`)}
                  className="inline-flex h-7 w-7 items-center justify-center rounded-md p-0 text-red-500 hover:bg-card hover:text-red-600 dark:text-red-300"
                >
                  <Trash2 size={13} aria-hidden="true" />
                </Button>
              </Hint>
              </>
            )}
          />
          </div>
        </Card>
      </div>

      {creating && (
        <RelationFormModal
          models={models}
          relationTypes={relationTypes}
          initialAssist={createAssist}
          onClose={() => {
            setCreating(false);
            setCreateAssist(false);
          }}
          onSaved={async (message) => {
            setCreating(false);
            setCreateAssist(false);
            toast.success(message);
            await load(true);
          }}
        />
      )}

      {editing && (
        <RelationFormModal
          relation={editing}
          models={models}
          relationTypes={relationTypes}
          onClose={() => setEditing(null)}
          onSaved={async (message) => {
            setEditing(null);
            toast.success(message);
            await load(true);
          }}
        />
      )}

      {dialog}
    </div>
  );
}

function RelationFormModal({
  relation = null,
  models,
  relationTypes,
  initialAssist = false,
  onClose,
  onSaved,
}: {
  /** An existing pair whose rule is being edited; the pair itself is fixed. */
  relation?: ModelRelation | null;
  models: CIType[];
  relationTypes: RelationType[];
  initialAssist?: boolean;
  onClose(): void;
  onSaved(message: string): void | Promise<void>;
}) {
  const { tr, locale } = useI18n();
  const { isAdmin } = usePermissions();
  const { confirmAction, dialog } = useDialogs();
  const editing = relation !== null;
  const [sourceID, setSourceID] = useState(String(relation?.parent.type.id ?? ''));
  const [targetID, setTargetID] = useState(String(relation?.child.type.id ?? ''));
  const [typeID, setTypeID] = useState(String(relation?.child.relation_type.id ?? ''));
  const [constraint, setConstraint] = useState(relation?.child.constraint ?? '0');
  const [sourceAttributes, setSourceAttributes] = useState<TypeAttribute[]>([]);
  const [targetAttributes, setTargetAttributes] = useState<TypeAttribute[]>([]);
  const [pairs, setPairs] = useState<AttributePair[]>(() => initialPairs(relation));
  const [attributesLoading, setAttributesLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [assistOpen, setAssistOpen] = useState(initialAssist && relation === null);

  useCMDBAssistantFacts({
    form_kind: 'model_relation',
    form_mode: editing ? 'edit' : 'create',
    source_model: models.find((model) => String(model.id) === sourceID)?.name,
    target_model: models.find((model) => String(model.id) === targetID)?.name,
  });

  useEffect(() => {
    let cancelled = false;
    if (!sourceID || !targetID) {
      setSourceAttributes([]);
      setTargetAttributes([]);
      setAttributesLoading(false);
      return;
    }
    // THE ROWS STAY; ONLY THEIR SELECTIONS BELONG TO THE OLD TYPES. The change
    // handlers clear the affected side before the fetch settles, so a stale
    // mapping cannot be submitted while the new attributes are loading.
    setSourceAttributes([]);
    setTargetAttributes([]);
    setAttributesLoading(true);
    void Promise.all([listTypeAttributes(sourceID), listTypeAttributes(targetID)])
      .then(([source, target]) => {
        if (cancelled) return;
        setSourceAttributes(source.attributes ?? []);
        setTargetAttributes(target.attributes ?? []);
      })
      .catch(() => {
        if (cancelled) return;
        setSourceAttributes([]);
        setTargetAttributes([]);
      })
      .finally(() => {
        if (!cancelled) setAttributesLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [sourceID, targetID]);

  const chooseSource = (next: string) => {
    setSourceID(next);
    setPairs((current) => current.map((pair) => ({ ...pair, source: '' })));
  };
  const chooseTarget = (next: string) => {
    setTargetID(next);
    setPairs((current) => current.map((pair) => ({ ...pair, target: '' })));
  };
  const chooseConstraint = (next: string) => {
    setConstraint(next);
    // The list rules depend on the constraint, so every mapping is re-checked.
    setPairs((current) => current.map((pair) => ({ ...pair, source: '', target: '' })));
  };

  // A deprecated type already on the relation must stay selectable; otherwise
  // opening the editor would silently drop it from the value.
  const typeOptions = useMemo(() => {
    const options = relationTypes.map((type) => ({ value: String(type.id), label: type.name }));
    if (relation) {
      const current = relation.child.relation_type;
      const value = String(current.id ?? '');
      if (value && !options.some((option) => option.value === value)) {
        options.unshift({ value, label: current.name || value });
      }
    }
    return options;
  }, [relation, relationTypes]);

  const submit = async () => {
    if (!sourceID || !targetID || !typeID) {
      setErr(tr('请选择源 CI 类型、目标 CI 类型和关联类型', 'Choose the source type, the target type and the relation type'));
      return;
    }
    if (sourceID === targetID) {
      setErr(tr('源 CI 类型和目标 CI 类型不能相同', 'The source and target types must be different'));
      return;
    }
    const partial = pairs.some((pair) => Boolean(pair.source) !== Boolean(pair.target));
    if (partial) {
      setErr(tr('属性关联需要同时选择源属性和目标属性', 'An attribute association needs both a source and a target attribute'));
      return;
    }
    const filled = pairs.filter((pair) => pair.source && pair.target);
    const parentAttrIDs = filled.map((pair) => Number(pair.source));
    const childAttrIDs = filled.map((pair) => Number(pair.target));

    // PROTECTION: an edit replaces what the hierarchy and topology expand
    // through, and every relation the rule governs changes with it. A create
    // has nothing to protect yet, so only an edit asks.
    if (relation && relationChanged(relation, { typeID, constraint, parentAttrIDs, childAttrIDs })) {
      const ok = await confirmAction(
        tr(
          `保存对「${relation.parent.type.alias || relation.parent.type.name} → ${relation.child.type.alias || relation.child.type.name}」的修改？层级、服务树和拓扑会按新规则展开；已经存在的实例关系（关联关系）不会被改写或删除。`,
          `Save the change to “${relation.parent.type.alias || relation.parent.type.name} → ${relation.child.type.alias || relation.child.type.name}”? The hierarchy, service trees and topology will follow the new rule; existing instance relations are not rewritten or removed.`,
        ),
      );
      if (!ok) return;
    }

    setSubmitting(true);
    setErr(null);
    try {
      await saveRelation(sourceID, targetID, {
        relation_type_id: Number(typeID),
        constraint,
        ...(filled.length > 0 ? { parent_attr_ids: parentAttrIDs, child_attr_ids: childAttrIDs } : {}),
      });
      await onSaved(editing ? tr('已更新模型关系', 'Relation updated') : tr('已创建模型关系', 'Relation created'));
    } catch (error) {
      setErr(describeError(error, editing ? tr('更新失败', 'Could not update it') : tr('创建失败', 'Could not create it')));
    } finally {
      setSubmitting(false);
    }
  };

  const options = models.map((model) => ({ value: String(model.id), label: model.alias || model.name }));

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={editing ? tr('编辑关系', 'Edit relation') : tr('新增关系', 'New relation')}
      footer={
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="outline" type="button" onClick={onClose} disabled={submitting}>
            {tr('取消', 'Cancel')}
          </Button>
          <Button variant="primary" type="button" onClick={() => void submit()} disabled={submitting}>
            {submitting ? tr('保存中…', 'Saving…') : tr('保存', 'Save')}
          </Button>
        </div>
      }
    >
      {err && (
        <div role="alert" className="mb-3 rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
          {err}
        </div>
      )}
      <div className="mb-3 flex flex-wrap items-center gap-2">
        {!editing && (
          <AIActionButton
            zh="AI 建议关系"
            en="AI suggest relation"
            onClick={() => setAssistOpen(true)}
            disabled={!isAdmin}
          />
        )}
        <Button
          variant="ghost"
          size="sm"
          type="button"
          onClick={() =>
            openAssistant({
              prompt: editing
                ? tr(
                    '我在 CMDB 里编辑一条已有的模型关系。请结合当前页面上下文帮我确认关系类型、关系约束和属性关联是否合理，并说明对层级和服务树的影响。不要直接写入数据。',
                    'I am editing an existing CMDB model relation. Use the current page context to check whether its relation type, constraint and attribute association are sound, and explain the impact on the hierarchy and service trees. Do not write data.',
                  )
                : tr(
                    '我在 CMDB 里新建一条模型关系（源 CI 类型 → 目标 CI 类型）。请结合当前页面上下文帮我确认关系类型、关系约束和属性关联，并说明对层级树的影响。不要直接写入数据。',
                    'I am creating a CMDB model relation (source CI type → target CI type). Use the current page context to help confirm the relation type, constraint and attribute association, and explain the hierarchy impact. Do not write data.',
                  ),
            })
          }
          className="inline-flex items-center gap-1.5 text-text-muted"
        >
          {tr('问 AI 助手', 'Ask the assistant')}
        </Button>
        {!isAdmin && (
          <span className="text-[11px] text-text-faint">{tr('AI 生成需要管理员权限', 'AI suggestions require an administrator')}</span>
        )}
      </div>
      {editing && relation && (
        <p className="mb-3 rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-[11px] leading-5 text-amber-700 dark:text-amber-300">
          {tr(
            '这条模型关系已经存在。修改关系类型、约束或属性关联会立即影响层级、服务树和拓扑；已经存在的实例关系（关联关系）不会被改写或删除。',
            'This model relation already exists. Changing its relation type, constraint or attribute association affects the hierarchy, service trees and topology immediately; existing instance relations are not rewritten or removed.',
          )}
        </p>
      )}
      <p className="mb-4 text-[11px] leading-5 text-text-faint">
        {tr(
          editing
            ? '源 CI 类型和目标 CI 类型是这条关系的身份，不能在编辑时改变；修改完成后点击保存。'
            : '配置源 CI 类型到目标 CI 类型的关系；完成时点击保存。',
          editing
            ? 'The source and target CI types identify this relation and cannot change while editing; save when done.'
            : 'Configure the relation from the source CI type to the target; save when done.',
        )}
      </p>
      <div className="flex flex-col gap-4">
        {editing && relation ? (
          <div className="grid gap-3 sm:grid-cols-2">
            {([
              { label: tr('源 CI 类型', 'Source CI type'), model: relation.parent.type },
              { label: tr('目标 CI 类型', 'Target CI type'), model: relation.child.type },
            ] as const).map((side) => (
              <div key={side.label}>
                <Label>{side.label}</Label>
                <div className="mt-1 flex min-w-0 items-center gap-2 rounded-md border border-border bg-bg/40 px-2.5 py-2">
                  <CMDBIcon value={side.model.icon} size={16} label={side.model.alias || side.model.name} />
                  <span className="min-w-0">
                    <span className="block truncate text-xs font-medium text-text">
                      {side.model.alias || side.model.name}
                    </span>
                    <span className="block truncate font-mono text-[10px] text-text-faint">{side.model.name}</span>
                  </span>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <>
            <div>
              <Label htmlFor="cmdb-relation-source">{tr('源 CI 类型', 'Source CI type')}</Label>
              <Select
                id="cmdb-relation-source"
                label={tr('源 CI 类型', 'Source CI type')}
                placeholder={tr('选择源 CI 类型', 'Select source CI type')}
                value={sourceID}
                onValueChange={chooseSource}
                options={options}
                searchable
                className="mt-1 w-full"
              />
            </div>
            <div>
              <Label htmlFor="cmdb-relation-target">{tr('目标 CI 类型', 'Target CI type')}</Label>
              <Select
                id="cmdb-relation-target"
                label={tr('目标 CI 类型', 'Target CI type')}
                placeholder={tr('选择目标 CI 类型', 'Select target CI type')}
                value={targetID}
                onValueChange={chooseTarget}
                options={options}
                searchable
                className="mt-1 w-full"
              />
            </div>
          </>
        )}
        <div>
          <Label htmlFor="cmdb-relation-type">{tr('关联类型', 'Relation type')}</Label>
          <Select
            id="cmdb-relation-type"
            label={tr('关联类型', 'Relation type')}
            placeholder={tr('选择关联类型', 'Select relation type')}
            value={typeID}
            onValueChange={setTypeID}
            options={typeOptions}
            className="mt-1 w-full"
          />
        </div>
        <div>
          <Label htmlFor="cmdb-relation-constraint">{tr('关系约束', 'Constraint')}</Label>
          <Select
            id="cmdb-relation-constraint"
            label={tr('关系约束', 'Constraint')}
            value={constraint}
            onValueChange={chooseConstraint}
            options={RELATION_CONSTRAINTS.map((item) => ({ value: item.value, label: tr(item.zh, item.en) }))}
            className="mt-1 w-full sm:w-56"
          />
        </div>
        <RelationAttributePairs
          sourceAttributes={sourceAttributes}
          targetAttributes={targetAttributes}
          pairs={pairs}
          onChange={setPairs}
          constraint={constraint}
          disabled={submitting}
          loading={attributesLoading}
        />
      </div>
      {!editing && (
        <FormAssistDialog
          open={assistOpen}
          onClose={() => setAssistOpen(false)}
          mode="model_relation"
          locale={locale}
          models={models.map((model) => ({ id: Number(model.id), name: model.name, alias: model.alias }))}
          relationTypes={relationTypes.map((type) => ({ id: type.id, name: type.name }))}
          sourceModelRef={sourceID || undefined}
          targetModelRef={targetID || undefined}
          onAccept={(suggested) => {
            setSourceID(String(suggested.source_model_id));
            setTargetID(String(suggested.target_model_id));
            setTypeID(String(suggested.relation_type_id));
            // Use the setter, not chooseConstraint: that handler clears mappings,
            // and these mappings are exactly what the suggestion just resolved.
            setConstraint(suggested.constraint);
            const count = Math.min(suggested.parent_attr_ids.length, suggested.child_attr_ids.length);
            setPairs(
              count > 0
                ? Array.from({ length: count }, (_, index) => ({
                    source: String(suggested.parent_attr_ids[index]),
                    target: String(suggested.child_attr_ids[index]),
                  }))
                : [{ source: '', target: '' }],
            );
          }}
        />
      )}
      {/* The protection confirmation is local to this modal, so it renders its
          own dialog rather than reaching for the page's. */}
      {dialog}
    </Modal>
  );
}

/** The attribute pairs a stored relation carries, in both ends' order. */
function relationPairIDs(relation: ModelRelation): { parent: number[]; child: number[] } {
  const parent = relation.child.parent_attr_ids?.length
    ? relation.child.parent_attr_ids
    : relation.parent.parent_attr_ids ?? [];
  const child = relation.child.child_attr_ids?.length
    ? relation.child.child_attr_ids
    : relation.parent.child_attr_ids ?? [];
  return { parent, child };
}

/** The form's opening pairs: the relation's mapping, or one empty row. */
function initialPairs(relation: ModelRelation | null): AttributePair[] {
  if (!relation) return [{ source: '', target: '' }];
  const { parent, child } = relationPairIDs(relation);
  const count = Math.min(parent.length, child.length);
  if (count === 0) return [{ source: '', target: '' }];
  return Array.from({ length: count }, (_, index) => ({
    source: String(parent[index]),
    target: String(child[index]),
  }));
}

/** Whether an edit would actually change the rule (and so needs confirming). */
function relationChanged(
  relation: ModelRelation,
  next: { typeID: string; constraint: string; parentAttrIDs: number[]; childAttrIDs: number[] },
): boolean {
  const current = relationPairIDs(relation);
  return (
    Number(next.typeID) !== Number(relation.child.relation_type.id) ||
    next.constraint !== (relation.child.constraint ?? '0') ||
    JSON.stringify(next.parentAttrIDs) !== JSON.stringify(current.parent) ||
    JSON.stringify(next.childAttrIDs) !== JSON.stringify(current.child)
  );
}
