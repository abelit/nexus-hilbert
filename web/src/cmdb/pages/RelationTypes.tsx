import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useCMDBAssistantFacts } from '../lib/assistantFacts';
import { MoreHorizontal, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui';
import { Card } from '@/components/ui/Card';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/DropdownMenu';
import { Hint } from '@/components/ui/Tooltip';
import { Checkbox } from '@/components/ui/Checkbox';
import { Input } from '@/components/ui/Input';
import { Select } from '@/components/ui/Select';
import { Textarea } from '@/components/ui/Textarea';
import { Label } from '@/components/ui/Label';
import { PageHeader } from '@/components/ui/PageHeader';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { useI18n } from '@/i18n/locale';
import { openAssistant } from '@/lib/assistantIntent';
import { usePermissions } from '@/store/me';
import { cn } from '@/lib/cn';

import { describeError } from '../api/http';
import {
  createRelationType,
  deleteRelationType,
  listRelationTypes,
  updateRelationType,
  type RelationType,
  type RelationTypeInput,
} from '../api/relationtype';
import { DataTable, type Column } from '../components/DataTable';
import { AIActionButton } from '../components/AIActionButton';
import { FormAssistDialog } from '../components/FormAssistDialog';
import { explainRelationTypePrompt } from '../lib/aiPrompts';
import { isValidColor } from '../lib/iconvalue';
import { useToast } from '../components/Toast';

// 关系类型 — the relation-type dictionary.
//
// THE FIRST CMDB PAGE, chosen because it is the smallest module: one table, two
// fields, no relations of its own. It exists to prove the shared layer against a
// real endpoint rather than against a fixture, so it uses every piece of it — the
// page header, the card, the data table, the modal form, the confirm dialog, the
// toast — and nothing else.
//
// THE WHOLE DICTIONARY IS ONE PAGE. It is a vocabulary, not a data set: a
// deployment has tens of entries, the endpoint returns all of them, and paging a
// client-side sorted list would sort only the slice on screen. A CMDB list that
// really is large (instances) pages on the server and reports its sort to it.
//
// WRITES ARE ADMINISTRATIVE. The dictionary is system vocabulary that every
// model's relations draw from, not per-instance data, so the backend gates the
// three write routes on the admin role and this page mirrors that by disabling
// them with a reason rather than letting the operator find out from a 403.

// The semantic mirror is a controlled vocabulary. Unknown values fall back to
// the raw word rather than being hidden: a future topocortex category should
// still be visible to the operator.
const CATEGORY_LABELS: Record<string, { zh: string; en: string }> = {
  structure: { zh: '结构', en: 'Structure' },
  runtime: { zh: '运行', en: 'Runtime' },
  dependency: { zh: '依赖', en: 'Dependency' },
  ownership: { zh: '归属', en: 'Ownership' },
  observability: { zh: '观测', en: 'Observability' },
  'failure-domain': { zh: '故障域', en: 'Failure domain' },
  'data-lineage': { zh: '数据血缘', en: 'Data lineage' },
};

const DIRECTION_LABELS: Record<string, { zh: string; en: string }> = {
  src_to_dst: { zh: '源→目标', en: 'Source → target' },
  dst_to_src: { zh: '目标→源', en: 'Target → source' },
  bidirectional: { zh: '双向', en: 'Bidirectional' },
};

export default function RelationTypesPage() {
  const { tr, locale } = useI18n();
  const { isAdmin } = usePermissions();
  const toast = useToast();
  const { confirmAction, dialog } = useDialogs();

  const [items, setItems] = useState<RelationType[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const [form, setForm] = useState<
    | { mode: 'create'; suggestion?: { name: string; color: string }; assist?: boolean }
    | { mode: 'edit'; row: RelationType }
    | null
  >(null);
  useCMDBAssistantFacts({ relation_type_count: items.length, editing: form ? form.mode : undefined });

  const load = useCallback(
    async (quiet = false) => {
      if (quiet) setRefreshing(true);
      else setLoading(true);
      setErr(null);
      try {
        const rows = await listRelationTypes();
        setItems(rows);
      } catch (error) {
        setErr(describeError(error, tr('无法读取关系类型', 'Could not load relation types')));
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

  const handleDelete = useCallback(
    async (row: RelationType) => {
      // THE CONFIRMATION NAMES THE THING, and `confirmAction` returns false both
      // on cancel and on unmount — so a page that closed mid-dialog cannot
      // approve a delete.
      const ok = await confirmAction(
        tr(
          `删除关系类型「${row.name}」？引用它的模型关系会失去这个类型。`,
          `Delete “${row.name}”? Model relations that use it lose the type.`,
        ),
      );
      if (!ok) return;
      try {
        await deleteRelationType(row.id);
        toast.success(tr('已删除', 'Deleted'));
        await load(true);
      } catch (error) {
        toast.error(describeError(error, tr('删除失败', 'Delete failed')));
      }
    },
    [confirmAction, load, toast, tr],
  );

  const adminTip = isAdmin
    ? undefined
    : tr('需要管理员权限', 'Administrator role required');

  const columns: Column<RelationType>[] = [
    {
      key: 'name',
      header: tr('名称', 'Name'),
      // THE NAME COLUMN TAKES A SHARE OF THE WIDTH, NOT ALL OF IT. `w-full`
      // made a wide window give the name hundreds of pixels of empty space and
      // squeezed the semantic columns into two-line islands at the far right.
      // These percentages keep the dictionary balanced from 1280 to 1920, and
      // the min widths keep every column readable when the table scrolls.
      width: 'w-[30%] min-w-[10rem]',
      sortable: true,
      sortValue: (row) => row.name,
      cell: (row) => (
        <div className="flex min-w-0 items-center gap-2">
          <span
            aria-hidden="true"
            className="h-2.5 w-2.5 shrink-0 rounded-full border border-border"
            style={{ backgroundColor: isValidColor(row.color) ? row.color : 'transparent' }}
          />
          <span
            className="min-w-0 truncate font-medium text-text"
            title={row.description ? `${row.name} — ${row.description}` : row.name}
          >
            {row.name}
          </span>
          {row.deprecated && (
            <span className="shrink-0 rounded border border-amber-500/40 bg-amber-500/5 px-1 py-0.5 text-[10px] text-amber-700 dark:text-amber-300">
              <span>{tr('已弃用', 'Deprecated')}</span>
              {row.replacement && (
                <span className="ml-1 font-mono" title={tr(`替代为 ${row.replacement}`, `Replaced by ${row.replacement}`)}>
                  → {row.replacement}
                </span>
              )}
            </span>
          )}
        </div>
      ),
    },
    {
      key: 'semantics',
      header: tr('语义', 'Semantics'),
      hideable: true,
      width: 'w-[13%] min-w-[7.5rem]',
      cell: (row) => {
        const category = CATEGORY_LABELS[row.category];
        const direction = DIRECTION_LABELS[row.direction];
        if (!row.category && !row.direction && !row.transitive) {
          return <span className="text-text-faint">—</span>;
        }
        return (
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            {row.category && (
              <span className="whitespace-nowrap rounded-full border border-border px-1.5 py-0.5 text-[10px] text-text-muted">
                {category ? tr(category.zh, category.en) : row.category}
              </span>
            )}
            {row.transitive && (
              <span className="whitespace-nowrap rounded-full border border-border px-1.5 py-0.5 text-[10px] text-text-muted">
                {tr('可传递', 'Transitive')}
              </span>
            )}
            {row.direction && (
              <span className="whitespace-nowrap text-[11px] text-text-faint">
                {direction ? tr(direction.zh, direction.en) : row.direction}
              </span>
            )}
          </div>
        );
      },
    },
    {
      key: 'inverse',
      header: tr('反向关系', 'Inverse'),
      hideable: true,
      width: 'w-[13%] min-w-[8rem]',
      // The connector reads inverse_of to reverse the endpoints. Keep it next
      // to direction rather than in a tooltip: it is the operator-visible half
      // of a direction mapping that the data cannot show.
      hideBelow: 1024,
      cell: (row) =>
        row.inverse_of ? (
          <code
            className="whitespace-nowrap font-mono text-[11px] text-text-muted"
            title={tr(
              'connector 读取该类型时反转端点',
              'The connector reverses the endpoints when it reads this type',
            )}
          >
            {row.inverse_of}
          </code>
        ) : (
          <span className="text-text-faint">—</span>
        ),
    },
    {
      key: 'propagation',
      header: tr('传播', 'Propagation'),
      hideable: true,
      width: 'w-[11%] min-w-[7rem]',
      cell: (row) =>
        row.propagates_default ? (
          <span className="whitespace-nowrap text-[11px] text-text-muted">
            {tr('传播', 'Propagates')} · {Number(row.weight_default ?? 0).toFixed(1)}
          </span>
        ) : (
          <span className="whitespace-nowrap text-[11px] text-text-faint">{tr('不传播', 'No')}</span>
        ),
    },
    {
      key: 'color',
      header: tr('颜色', 'Colour'),
      hideable: true,
      width: 'w-[9%] min-w-[6rem]',
      // The name cell already carries the colour dot; the hex is secondary and
      // yields its width to identity/semantics on narrow screens.
      hideBelow: 900,
      cell: (row) =>
        row.color ? (
          <code className="font-mono text-[11px] text-text-muted">{row.color}</code>
        ) : (
          <span className="text-text-faint">—</span>
        ),
    },
    {
      key: 'updated',
      header: tr('最近修改', 'Last changed'),
      hideable: true,
      defaultHidden: true,
      width: 'w-[12%]',
      sortable: true,
      sortValue: (row) => row.updated_at ?? '',
      cell: (row) => (
        <span className="whitespace-nowrap text-[11px] text-text-muted">{formatStamp(row.updated_at)}</span>
      ),
    },
  ];

  return (
    <div className="flex h-full min-h-0 w-full min-w-0 flex-col">
      <PageHeader
        title={tr('关系类型', 'Relation types')}
        subtitle={tr(
          '关系类型是所有模型共用的一套词表；模型关系从它里面挑选。',
          'The vocabulary every model’s relations draw from.',
        )}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <AIActionButton
              zh="AI 生成关系类型"
              en="AI suggest relation type"
              onClick={() => setForm({ mode: 'create', assist: true })}
              disabled={!isAdmin}
            />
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
            <Hint content={adminTip}>
              <Button
                variant="primary"
                size="sm"
                type="button"
                onClick={() => setForm({ mode: 'create' })}
                disabled={!isAdmin}
                className="inline-flex items-center gap-1.5 font-medium text-accent-fg"
              >
                <Plus size={12} aria-hidden="true" />
                {tr('新建', 'New')}
              </Button>
            </Hint>
          </div>
        }
      />

      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto p-6">
        <Card>
          <DataTable
            columns={columns}
            rows={items}
            rowKey={(row) => row.id}
            loading={loading}
            error={err}
            onRetry={() => void load()}
            storageKey="relation-types"
            // Every data column is proportional, so the action column gets a
            // share of the remainder instead of absorbing all of it; without
            // this the two icons sat at the left of a 380px cell on a wide
            // window. Its min-content width still keeps them from being cut.
            actionsWidth="w-[5%]"
            empty={tr('还没有关系类型', 'No relation types yet')}
            actions={(row) => (
              <div className="flex items-center gap-1 whitespace-nowrap">
                <AIActionButton
                  iconOnly
                  zh="AI 解读关系类型"
                  en="AI explain relation type"
                  onClick={() =>
                    openAssistant({ prompt: explainRelationTypePrompt(row.name, row.color, locale) })
                  }
                />
                {/* THE OPERATION COLUMN STAYS NARROW. Two frequently used
                    actions stay icons; edit and delete live behind a menu, the
                    same split the resource list uses. */}
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        variant="plain"
                        size="sm"
                        type="button"
                        aria-label={tr(`关系类型 ${row.name} 的更多操作`, `More actions for relation type ${row.name}`)}
                        title={
                          adminTip ??
                          tr(`关系类型 ${row.name} 的更多操作`, `More actions for relation type ${row.name}`)
                        }
                        className="inline-flex h-7 w-7 items-center justify-center rounded-md p-0 text-text-faint hover:text-text"
                      />
                    }
                  >
                    <MoreHorizontal size={14} aria-hidden="true" />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-40 p-1">
                    <DropdownMenuItem
                      onClick={() => setForm({ mode: 'edit', row })}
                      disabled={!isAdmin}
                      title={adminTip}
                      className="gap-2"
                    >
                      <Pencil size={12} aria-hidden="true" />
                      {tr('编辑', 'Edit')}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      onClick={() => void handleDelete(row)}
                      disabled={!isAdmin}
                      title={adminTip}
                      className="gap-2 text-red-600 dark:text-red-300"
                    >
                      <Trash2 size={12} aria-hidden="true" />
                      {tr('删除', 'Delete')}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            )}
          />
        </Card>
      </div>

      {form && (
        <RelationTypeForm
          row={form.mode === 'edit' ? form.row : null}
          suggestion={form.mode === 'create' ? form.suggestion : undefined}
          initialAssist={form.mode === 'create' ? form.assist : undefined}
          onClose={() => setForm(null)}
          onSaved={async (message) => {
            setForm(null);
            toast.success(message);
            await load(true);
          }}
        />
      )}

      {dialog}
    </div>
  );
}

// --- the form ---

type FormState = {
  name: string;
  color: string;
  category: string;
  direction: string;
  propagatesDefault: boolean;
  weightDefault: string;
  inverseOf: string;
  transitive: boolean;
  subPropertyOf: string;
  displayNameZH: string;
  displayNameEN: string;
  description: string;
  deprecated: boolean;
  replacement: string;
  revision: string;
  displayNameOverride: string;
};

function initialState(row: RelationType | null, suggestion?: { name: string; color: string }): FormState {
  return {
    name: row?.name ?? suggestion?.name ?? '',
    color: row?.color ?? suggestion?.color ?? '',
    category: row?.category ?? '',
    direction: row?.direction ?? '',
    propagatesDefault: row?.propagates_default ?? false,
    weightDefault: row ? String(row.weight_default ?? 0) : '1',
    inverseOf: row?.inverse_of ?? '',
    transitive: row?.transitive ?? false,
    subPropertyOf: row?.sub_property_of?.join(', ') ?? '',
    displayNameZH: row?.display_name_zh ?? '',
    displayNameEN: row?.display_name_en ?? '',
    description: row?.description ?? '',
    deprecated: row?.deprecated ?? false,
    replacement: row?.replacement ?? '',
    revision: row ? String(row.revision ?? 0) : '',
    displayNameOverride: row?.display_name_override ?? '',
  };
}

function RelationTypeForm({
  row,
  suggestion,
  initialAssist = false,
  onClose,
  onSaved,
}: {
  row: RelationType | null;
  suggestion?: { name: string; color: string };
  initialAssist?: boolean;
  onClose(): void;
  onSaved(message: string): void | Promise<void>;
}) {
  const { tr, locale } = useI18n();
  const { isAdmin } = usePermissions();
  const [form, setForm] = useState<FormState>(() => initialState(row, suggestion));
  const [submitting, setSubmitting] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [assistOpen, setAssistOpen] = useState(initialAssist);

  useCMDBAssistantFacts({
    form_kind: 'relation_type',
    form_mode: row ? 'edit' : 'create',
    relation_type_name: row?.name,
  });

  const update = (patch: Partial<FormState>) => setForm((current) => ({ ...current, ...patch }));

  const nameId = 'cmdb-relation-type-name';
  const colorId = 'cmdb-relation-type-color';
  const colorInvalid = form.color.trim() !== '' && !isValidColor(form.color.trim());

  const directionOptions = [
    { value: '', label: tr('未设置', 'Not set') },
    ...Object.entries(DIRECTION_LABELS).map(([value, label]) => ({ value, label: tr(label.zh, label.en) })),
  ];
  if (form.direction && !DIRECTION_LABELS[form.direction]) {
    directionOptions.push({ value: form.direction, label: form.direction });
  }

  const submit = async () => {
    const trimmed = form.name.trim();
    if (!trimmed) {
      setErr(tr('名称不能为空', 'A name is required'));
      return;
    }
    if (colorInvalid) {
      setErr(tr('颜色要写成 #rrggbb', 'The colour must look like #rrggbb'));
      return;
    }
    const weightRaw = form.weightDefault.trim();
    const weightDefault = weightRaw === '' ? 0 : Number(weightRaw);
    if (!Number.isFinite(weightDefault) || weightDefault < 0 || weightDefault > 1) {
      setErr(tr('传播权重需为 0–1 之间的数字', 'The propagation weight must be between 0 and 1'));
      return;
    }
    const revisionRaw = form.revision.trim();
    const revision = revisionRaw === '' ? 0 : Number(revisionRaw);
    if (!Number.isInteger(revision) || revision < 0 || revision > 2147483647) {
      setErr(tr('修订号需为非负整数', 'The revision must be a non-negative integer'));
      return;
    }
    const subPropertyOf = form.subPropertyOf.split(/[,，]/).map((item) => item.trim()).filter(Boolean);
    const input: RelationTypeInput = {
      name: trimmed,
      color: form.color.trim(),
      category: form.category.trim(),
      direction: form.direction,
      propagates_default: form.propagatesDefault,
      weight_default: weightDefault,
      inverse_of: form.inverseOf.trim(),
      transitive: form.transitive,
      sub_property_of: subPropertyOf,
      display_name_zh: form.displayNameZH.trim(),
      display_name_en: form.displayNameEN.trim(),
      description: form.description.trim(),
      deprecated: form.deprecated,
      replacement: form.replacement.trim(),
      revision,
      display_name_override: form.displayNameOverride.trim(),
    };
    setSubmitting(true);
    setErr(null);
    try {
      if (row) await updateRelationType(row.id, input);
      else await createRelationType(input);
      await onSaved(row ? tr('已保存', 'Saved') : tr('已创建', 'Created'));
    } catch (error) {
      // THE INPUT SURVIVES A FAILURE, so a retry does not retype the form.
      setErr(describeError(error, tr('保存失败', 'Could not save')));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={row ? tr('编辑关系类型', 'Edit relation type') : tr('新建关系类型', 'New relation type')}
      footer={
        <div className="flex justify-end gap-2">
          <Button variant="outline" type="button" onClick={onClose} disabled={submitting}>
            {tr('取消', 'Cancel')}
          </Button>
          <Button variant="primary" type="submit" form="cmdb-relation-type-form" disabled={submitting}>
            {submitting ? tr('保存中…', 'Saving…') : tr('保存', 'Save')}
          </Button>
        </div>
      }
    >
      {/* `type="submit"` IS EXPLICIT: the shared Button defaults to `button`, so a
          form needs either this or a handler — relying on the browser's implicit
          submit would not happen at all. */}
      <form
        id="cmdb-relation-type-form"
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
        className="flex flex-col gap-4"
      >
        {err && (
          <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
            {err}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <AIActionButton
            zh="AI 生成关系类型"
            en="AI suggest relation type"
            onClick={() => setAssistOpen(true)}
            disabled={!isAdmin}
          />
          <Button
            variant="ghost"
            size="sm"
            type="button"
            onClick={() =>
              openAssistant({
                prompt: tr(
                  '我在 CMDB 里新建或编辑关系类型。关系类型是模型关系共用的词表；请结合当前页面上下文帮我确认名称、颜色和语义字段，并说明它适合哪些模型关系。不要直接写入数据。',
                  'I am creating or editing a CMDB relation type, the shared vocabulary for model relations. Use the current page context to help confirm its name, colour and semantic fields and explain which model relations suit it. Do not write data.',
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

        <FormSection title={tr('基本信息', 'Basics')}>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor={nameId}>{tr('名称', 'Name')}</Label>
              <Input
                id={nameId}
                required
                maxLength={64}
                value={form.name}
                onChange={(event) => update({ name: event.target.value })}
                aria-invalid={err !== null && !form.name.trim() ? true : undefined}
                className="mt-1 w-full"
              />
            </div>
            <div>
              <Label htmlFor={colorId}>{tr('颜色', 'Colour')}</Label>
              <div className="mt-1 flex items-center gap-2">
                <span
                  aria-hidden="true"
                  className="h-6 w-6 shrink-0 rounded border border-border"
                  style={{ backgroundColor: isValidColor(form.color.trim()) ? form.color.trim() : 'transparent' }}
                />
                <Input
                  id={colorId}
                  value={form.color}
                  placeholder="#6366f1"
                  onChange={(event) => update({ color: event.target.value })}
                  aria-invalid={colorInvalid || undefined}
                  aria-describedby={`${colorId}-hint`}
                  className="w-40 font-mono"
                />
              </div>
              <p id={`${colorId}-hint`} className="mt-1 text-[11px] text-text-faint">
                {tr('留空表示不指定颜色；关系图按它着色。', 'Leave empty for no colour; the relation graph uses it.')}
              </p>
            </div>
          </div>
        </FormSection>

        <FormSection title={tr('语义与传播', 'Semantics and propagation')}>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="cmdb-relation-type-category">{tr('语义分类', 'Category')}</Label>
              <Input
                id="cmdb-relation-type-category"
                list="cmdb-relation-type-category-options"
                maxLength={32}
                value={form.category}
                onChange={(event) => update({ category: event.target.value })}
                aria-describedby="cmdb-relation-type-category-hint"
                className="mt-1 w-full"
              />
              <datalist id="cmdb-relation-type-category-options">
                {Object.entries(CATEGORY_LABELS).map(([value, label]) => (
                  <option key={value} value={value}>{tr(label.zh, label.en)}</option>
                ))}
              </datalist>
              <p id="cmdb-relation-type-category-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('如 structure、runtime、dependency，可填写新分类。', 'e.g. structure, runtime, dependency; new categories are allowed.')}
              </p>
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-direction">{tr('方向', 'Direction')}</Label>
              <Select
                id="cmdb-relation-type-direction"
                label={tr('方向', 'Direction')}
                value={form.direction}
                onValueChange={(value) => update({ direction: value })}
                options={directionOptions}
                className="mt-1 w-full"
              />
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-inverse">{tr('反向关系', 'Inverse relation')}</Label>
              <Input
                id="cmdb-relation-type-inverse"
                maxLength={64}
                value={form.inverseOf}
                placeholder="PART_OF"
                onChange={(event) => update({ inverseOf: event.target.value })}
                aria-describedby="cmdb-relation-type-inverse-hint"
                className="mt-1 w-full font-mono"
              />
              <p id="cmdb-relation-type-inverse-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('connector 读取该类型时反转端点。', 'The connector reverses the endpoints when it reads this type.')}
              </p>
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-weight">{tr('传播权重', 'Propagation weight')}</Label>
              <Input
                id="cmdb-relation-type-weight"
                type="number"
                min={0}
                max={1}
                step={0.1}
                value={form.weightDefault}
                onChange={(event) => update({ weightDefault: event.target.value })}
                aria-describedby="cmdb-relation-type-weight-hint"
                className="mt-1 w-40"
              />
              <p id="cmdb-relation-type-weight-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('0–1 之间；仅在开启传播时生效。', 'Between 0 and 1; used when propagation is on.')}
              </p>
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-sub-property">{tr('子属性', 'Sub-properties')}</Label>
              <Input
                id="cmdb-relation-type-sub-property"
                value={form.subPropertyOf}
                placeholder="DEPENDS_ON, CALLS"
                onChange={(event) => update({ subPropertyOf: event.target.value })}
                aria-describedby="cmdb-relation-type-sub-property-hint"
                className="mt-1 w-full font-mono"
              />
              <p id="cmdb-relation-type-sub-property-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('多个名称用逗号分隔。', 'Separate multiple names with commas.')}
              </p>
            </div>
            <div className="flex flex-col justify-end gap-2 pb-1">
              <label className="flex cursor-pointer items-center gap-2 text-xs text-text">
                <Checkbox
                  checked={form.transitive}
                  onCheckedChange={(next) => update({ transitive: next === true })}
                />
                <span>{tr('可传递', 'Transitive')}</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-xs text-text">
                <Checkbox
                  checked={form.propagatesDefault}
                  onCheckedChange={(next) => update({ propagatesDefault: next === true })}
                />
                <span>{tr('默认传播故障', 'Propagates by default')}</span>
              </label>
            </div>
          </div>
        </FormSection>

        <FormSection title={tr('显示与说明', 'Display and description')}>
          <div className="grid gap-3 sm:grid-cols-3">
            <div>
              <Label htmlFor="cmdb-relation-type-display-zh">{tr('中文显示名', 'Chinese display name')}</Label>
              <Input
                id="cmdb-relation-type-display-zh"
                maxLength={128}
                value={form.displayNameZH}
                onChange={(event) => update({ displayNameZH: event.target.value })}
                className="mt-1 w-full"
              />
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-display-en">{tr('英文显示名', 'English display name')}</Label>
              <Input
                id="cmdb-relation-type-display-en"
                maxLength={128}
                value={form.displayNameEN}
                onChange={(event) => update({ displayNameEN: event.target.value })}
                className="mt-1 w-full"
              />
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-display-override">{tr('列表显示名', 'List display override')}</Label>
              <Input
                id="cmdb-relation-type-display-override"
                maxLength={128}
                value={form.displayNameOverride}
                onChange={(event) => update({ displayNameOverride: event.target.value })}
                aria-describedby="cmdb-relation-type-display-override-hint"
                className="mt-1 w-full"
              />
              <p id="cmdb-relation-type-display-override-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('仅影响 CMDB 本地展示。', 'Presentation in CMDB only.')}
              </p>
            </div>
          </div>
          <div>
            <Label htmlFor="cmdb-relation-type-description">{tr('说明', 'Description')}</Label>
            <Textarea
              id="cmdb-relation-type-description"
              maxLength={4096}
              value={form.description}
              onChange={(event) => update({ description: event.target.value })}
              className="mt-1 w-full"
            />
          </div>
        </FormSection>

        <FormSection title={tr('状态', 'Status')}>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="cmdb-relation-type-replacement">{tr('替代关系', 'Replacement')}</Label>
              <Input
                id="cmdb-relation-type-replacement"
                maxLength={64}
                value={form.replacement}
                placeholder="RUNS_ON"
                onChange={(event) => update({ replacement: event.target.value })}
                aria-describedby="cmdb-relation-type-replacement-hint"
                className="mt-1 w-full font-mono"
              />
              <p id="cmdb-relation-type-replacement-hint" className="mt-1 text-[11px] text-text-faint">
                {tr('弃用后建议使用的关系类型名称。', 'Relation type to use instead once deprecated.')}
              </p>
            </div>
            <div>
              <Label htmlFor="cmdb-relation-type-revision">{tr('修订号', 'Revision')}</Label>
              <Input
                id="cmdb-relation-type-revision"
                type="number"
                min={0}
                step={1}
                value={form.revision}
                onChange={(event) => update({ revision: event.target.value })}
                className="mt-1 w-40"
              />
            </div>
          </div>
          <label className="flex w-fit cursor-pointer items-center gap-2 text-xs text-text">
            <Checkbox
              checked={form.deprecated}
              onCheckedChange={(next) => update({ deprecated: next === true })}
            />
            <span>{tr('已弃用', 'Deprecated')}</span>
          </label>
        </FormSection>
      </form>
      <FormAssistDialog
        open={assistOpen}
        onClose={() => setAssistOpen(false)}
        mode="relation_type"
        locale={locale}
        onAccept={(suggested) => {
          update({ name: suggested.name, color: suggested.color });
        }}
      />
      {submitting && <span className="sr-only" role="status">{tr('保存中', 'Saving')}</span>}
    </Modal>
  );
}

function FormSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="flex min-w-0 flex-col gap-3 rounded-md border border-border p-3">
      <legend className="px-1 text-[11px] font-medium text-text-muted">{title}</legend>
      {children}
    </fieldset>
  );
}

/** Renders the backend's RFC 3339 timestamp in the console's usual form. */
function formatStamp(raw?: string): string {
  if (!raw) return '—';
  const parsed = new Date(raw);
  if (Number.isNaN(parsed.getTime())) return raw;
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`;
}
