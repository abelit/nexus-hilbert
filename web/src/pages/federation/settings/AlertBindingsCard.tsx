import { useCallback, useEffect, useState } from 'react';
import { Bell, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';

import {
  Button,
  Card,
  Chip,
  EmptyStateCard,
  Switch,
} from '@/components/ui';
import { useDialogs } from '@/components/ui/useDialogs';
import { ApiError } from '@/api/client';
import { useI18n } from '@/i18n/locale';
import {
  deleteAlertBinding,
  getAlertBinding,
  listAlertBindings,
  publishAlertBinding,
  updateAlertBinding,
  type AlertBindingView,
} from '@/api/alertBindings';
import { getColumns, saveColumns, type DisplayColumn, type FederationKind } from '@/api/federation';
import { AlertBindingEditor, AlertBindingVersionsDialog } from './AlertBindingEditor';
import { planAlertColumnSync, resolveAlertColumnKind } from './alertColumns';

export { generateAlertColumnKey, planAlertColumnSync, sha1Hex } from './alertColumns';

function formatTime(value?: string): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export function AlertBindingsCard() {
  const { tr } = useI18n();
  const { confirmAction, dialog } = useDialogs();
  const [rows, setRows] = useState<AlertBindingView[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState<string | null>(null);
  const [ok, setOk] = useState<string | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [syncAvailability, setSyncAvailability] = useState<
    Record<string, { loaded: boolean; hasColumns: boolean }>
  >({});
  const [editor, setEditor] = useState<{ key: string | null } | null>(null);
  const [versionsFor, setVersionsFor] = useState<AlertBindingView | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await listAlertBindings();
      const items = res.items ?? [];
      setRows(items);
      setErr(null);
      // The list DTO has no display summary, so resolve display.columns
      // availability in the background to disable/hint the sync action.
      void Promise.all(
        items.map(async (row) => {
          try {
            const detail = await getAlertBinding(row.key);
            const definition =
              detail.draft && Object.keys(detail.draft).length > 0 ? detail.draft : detail.definition;
            const hasColumns = Boolean(definition?.display?.columns?.length);
            setSyncAvailability((prev) => ({
              ...prev,
              [row.key]: { loaded: true, hasColumns },
            }));
          } catch {
            // Fall back to fetching the detail on click.
          }
        }),
      );
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function toggleEnabled(row: AlertBindingView, checked: boolean) {
    if (busyKey) return;
    setBusyKey(row.key);
    setErr(null);
    setOk(null);
    try {
      await updateAlertBinding(row.key, { enabled: checked });
      await load();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setBusyKey(null);
    }
  }

  async function remove(row: AlertBindingView) {
    if (busyKey) return;
    const confirmed = await confirmAction(
      tr(`删除告警表单映射「${row.name}」（${row.key}）？版本历史会保留。`, `Delete alert form binding “${row.name}” (${row.key})? Version history is kept.`),
    );
    if (!confirmed) return;
    setBusyKey(row.key);
    setErr(null);
    setOk(null);
    try {
      await deleteAlertBinding(row.key);
      setOk(tr(`已删除 ${row.key}`, `Deleted ${row.key}`));
      await load();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setBusyKey(null);
    }
  }

  async function publish(row: AlertBindingView) {
    if (busyKey) return;
    const confirmed = await confirmAction(
      tr(
        `发布「${row.name}」？将校验草稿并生成新的不可变版本。`,
        `Publish “${row.name}”? The draft will be validated and a new immutable version created.`,
      ),
    );
    if (!confirmed) return;
    setBusyKey(row.key);
    setErr(null);
    setOk(null);
    try {
      const res = await publishAlertBinding(row.key);
      setOk(tr(`已发布 ${row.key} v${res.version}`, `Published ${row.key} v${res.version}`));
      await load();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setBusyKey(null);
    }
  }

  async function syncColumns(row: AlertBindingView) {
    if (busyKey) return;
    setBusyKey(row.key);
    setErr(null);
    setOk(null);
    try {
      const detail = await getAlertBinding(row.key);
      const definition =
        detail.draft && Object.keys(detail.draft).length > 0 ? detail.draft : detail.definition;
      const kind: FederationKind = resolveAlertColumnKind(definition);
      const existing = await getColumns(kind);
      const plan = planAlertColumnSync(
        {
          key: row.key,
          definition,
        },
        (existing.items ?? []) as DisplayColumn[],
      );
      if (!plan.ok) {
        setErr(plan.error);
        return;
      }
      await saveColumns(plan.kind, plan.columns);
      const syncedCount = plan.columns.filter((column) => column.key.startsWith('alert_')).length;
      setOk(tr(`已同步 ${syncedCount} 列到 ${plan.kind}`, `Synced ${syncedCount} columns to ${plan.kind}`));
      await load();
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setBusyKey(null);
    }
  }

  return (
    <Card className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-text">{tr('告警表单映射', 'Alert form bindings')}</h3>
          <p className="mt-1 text-xs text-text-muted">
            {tr(
              '配置 Alertmanager 告警到宜搭流程表单的映射；发布后由 Morse 定时同步，可在线预览并派生展示列。',
              'Configure Alertmanager to Yida form mappings; Morse syncs published versions and previews run online.',
            )}
          </p>
        </div>
        <div className="flex gap-2">
          <Button variant="outline" size="sm" type="button" onClick={() => void load()} disabled={loading}>
            <RefreshCw size={12} className={loading ? 'animate-spin' : undefined} />
            {tr('刷新', 'Refresh')}
          </Button>
          <Button variant="primary" size="sm" type="button" onClick={() => setEditor({ key: null })}>
            <Plus size={12} />
            {tr('新建', 'New binding')}
          </Button>
        </div>
      </div>

      {err && (
        <div role="alert" className="mb-2 rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
          {err}
        </div>
      )}
      {ok && (
        <div role="status" className="mb-2 rounded-md border border-emerald-500/40 bg-emerald-500/5 px-3 py-2 text-xs text-emerald-300">
          {ok}
        </div>
      )}

      {loading ? (
        <p className="py-6 text-center text-xs text-text-faint">{tr('加载中…', 'Loading…')}</p>
      ) : rows.length === 0 ? (
        err ? null : (
          <EmptyStateCard
            icon={Bell}
            title={tr('尚未配置告警表单映射', 'No alert form bindings yet')}
            hint={tr(
              '新建一个 binding，配置匹配规则、字段映射和预览后发布。',
              'Create a binding, configure match rules and field mappings, preview it, then publish.',
            )}
            action={
              <Button variant="primary" size="sm" type="button" onClick={() => setEditor({ key: null })}>
                {tr('新建', 'New binding')}
              </Button>
            }
          />
        )
      ) : (
        <div className="og-resource-table overflow-x-auto" data-variant="quiet">
          <table className="w-full min-w-[960px] text-xs">
            <thead>
              <tr>
                <th>{tr('Key', 'Key')}</th>
                <th>{tr('名称', 'Name')}</th>
                <th>{tr('启用', 'Enabled')}</th>
                <th>{tr('优先级', 'Priority')}</th>
                <th>{tr('当前版本', 'Active version')}</th>
                <th>{tr('更新时间', 'Updated at')}</th>
                <th className="text-right">{tr('操作', 'Actions')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.key}>
                  <td className="font-mono text-[11px] text-text">{row.key}</td>
                  <td className="font-medium text-text">{row.name}</td>
                  <td>
                    <Switch
                      checked={row.enabled}
                      onCheckedChange={(checked) => void toggleEnabled(row, checked)}
                      aria-label={tr('启用', 'Enabled')}
                      disabled={busyKey === row.key}
                    />
                  </td>
                  <td className="text-text-muted">{row.priority}</td>
                  <td>
                    {row.active_version > 0 ? (
                      <Chip tone="info">v{row.active_version}</Chip>
                    ) : (
                      <span className="text-text-faint">{tr('未发布', 'Unpublished')}</span>
                    )}
                  </td>
                  <td className="text-text-muted">{formatTime(row.updated_at)}</td>
                  <td className="whitespace-nowrap text-right">
                    {(() => {
                      const availability = syncAvailability[row.key];
                      const syncBlocked = Boolean(availability?.loaded && !availability.hasColumns);
                      const syncHint = syncBlocked
                        ? tr(
                            'display.columns 为空，请先在编辑器中勾选要派生的展示列。',
                            'display.columns is empty; select columns to derive in the editor first.',
                          )
                        : undefined;
                      return (
                    <div className="flex flex-wrap justify-end gap-1">
                      <Button
                        variant="subtle"
                        size="sm"
                        type="button"
                        disabled={busyKey === row.key}
                        onClick={() => void publish(row)}
                      >
                        {tr('发布', 'Publish')}
                      </Button>
                      <Button
                        variant="subtle"
                        size="sm"
                        type="button"
                        onClick={() => setVersionsFor(row)}
                      >
                        {tr('版本', 'Versions')}
                      </Button>
                      <Button
                        variant="subtle"
                        size="sm"
                        type="button"
                        onClick={() => setVersionsFor(row)}
                      >
                        {tr('回滚', 'Roll back')}
                      </Button>
                      <Button
                        variant="subtle"
                        size="sm"
                        type="button"
                        aria-label={tr('从告警映射同步展示列', 'Sync display columns from binding')}
                        disabled={busyKey === row.key || syncBlocked}
                        title={syncHint}
                        onClick={() => void syncColumns(row)}
                      >
                        {tr('同步展示列', 'Sync columns')}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        type="button"
                        aria-label={tr('编辑', 'Edit')}
                        onClick={() => setEditor({ key: row.key })}
                      >
                        <Pencil size={12} />
                      </Button>
                      <Button
                        variant="dangerGhost"
                        size="sm"
                        type="button"
                        aria-label={tr('删除', 'Delete')}
                        disabled={busyKey === row.key}
                        onClick={() => void remove(row)}
                      >
                        <Trash2 size={12} />
                      </Button>
                      {syncHint && (
                        <p className="mt-1 w-full text-right text-[11px] text-text-faint">{syncHint}</p>
                      )}
                    </div>
                      );
                    })()}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {editor && (
        <AlertBindingEditor
          bindingKey={editor.key}
          onClose={() => setEditor(null)}
          onSaved={async () => {
            setEditor(null);
            await load();
          }}
        />
      )}
      {versionsFor && (
        <AlertBindingVersionsDialog
          bindingKey={versionsFor.key}
          bindingName={versionsFor.name}
          onClose={() => setVersionsFor(null)}
          onRolledBack={load}
        />
      )}
      {dialog}
    </Card>
  );
}
