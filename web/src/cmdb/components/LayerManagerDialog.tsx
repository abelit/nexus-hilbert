import { useCallback, useEffect, useState, type CSSProperties } from 'react';
import { ArrowDown, ArrowUp, Layers, Pencil, Plus, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui';
import { Input } from '@/components/ui/Input';
import { Label } from '@/components/ui/Label';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { useI18n } from '@/i18n/locale';
import { cn } from '@/lib/cn';

import { describeError } from '../api/http';
import {
  createTypeLayer,
  deleteTypeLayer,
  listTypeLayers,
  reorderTypeLayers,
  updateTypeLayer,
  type TypeLayer,
} from '../api/layers';
import { setLayerDefinitions } from '../lib/ci-layers';
import { useToast } from './Toast';

type EditorState = {
  mode: 'create' | 'edit';
  originalCode?: string;
  code: string;
  name: string;
  nameEn: string;
  color: string;
  darkColor: string;
};

export function LayerManagerDialog({
  open,
  canEdit,
  onClose,
}: {
  open: boolean;
  canEdit: boolean;
  onClose(): void;
}) {
  const { tr } = useI18n();
  const toast = useToast();
  const { confirmAction, dialog } = useDialogs();
  const [layers, setLayers] = useState<TypeLayer[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [editor, setEditor] = useState<EditorState | null>(null);
  const [saving, setSaving] = useState(false);

  const applyLayers = useCallback((got: TypeLayer[]) => {
    setLayers(got);
    setLayerDefinitions(got);
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      applyLayers(await listTypeLayers());
    } catch (err) {
      setError(describeError(err, tr('无法读取架构层级', 'Could not load architecture layers')));
    } finally {
      setLoading(false);
    }
  }, [applyLayers, tr]);

  useEffect(() => {
    if (!open) return;
    setEditor(null);
    void load();
  }, [load, open]);

  const startCreate = () => {
    setError('');
    setEditor({
      mode: 'create', code: '', name: '', nameEn: '',
      color: '#64748B', darkColor: '#94A3B8',
    });
  };

  const startEdit = (layer: TypeLayer) => {
    setError('');
    setEditor({
      mode: 'edit', originalCode: layer.code, code: layer.code,
      name: layer.name, nameEn: layer.name_en,
      color: layer.color || '#64748B', darkColor: layer.dark_color || layer.color || '#94A3B8',
    });
  };

  const save = async () => {
    if (!editor || saving) return;
    const code = editor.code.trim().toUpperCase();
    const name = editor.name.trim();
    if (!name) {
      setError(tr('层级名称不能为空', 'Layer name is required'));
      return;
    }
    if (editor.mode === 'create' && !code) {
      setError(tr('层级编码不能为空', 'Layer code is required'));
      return;
    }
    setSaving(true);
    setError('');
    try {
      if (editor.mode === 'create') {
        await createTypeLayer({
          code, name, name_en: editor.nameEn.trim(), color: editor.color, dark_color: editor.darkColor,
        });
        toast.success(tr('层级已创建', 'Layer created'));
      } else if (editor.originalCode) {
        await updateTypeLayer(editor.originalCode, {
          name, name_en: editor.nameEn.trim(), color: editor.color, dark_color: editor.darkColor,
        });
        toast.success(tr('层级已保存', 'Layer saved'));
      }
      setEditor(null);
      await load();
    } catch (err) {
      setError(describeError(err, tr('保存层级失败', 'Could not save layer')));
    } finally {
      setSaving(false);
    }
  };

  const remove = async (layer: TypeLayer) => {
    const ok = await confirmAction(tr(
      `删除架构层级「${layer.name} (${layer.code})」？仍有模型使用该层级时后端会拒绝删除。`,
      `Delete architecture layer “${layer.name} (${layer.code})”? The backend refuses while models still use it.`,
    ));
    if (!ok) return;
    setError('');
    try {
      await deleteTypeLayer(layer.code);
      if (editor?.originalCode === layer.code) setEditor(null);
      toast.success(tr('层级已删除', 'Layer deleted'));
      await load();
    } catch (err) {
      const message = describeError(err, tr('删除层级失败', 'Could not delete layer'));
      setError(message);
      toast.error(message);
    }
  };

  const move = async (index: number, delta: -1 | 1) => {
    const target = index + delta;
    if (target < 0 || target >= layers.length) return;
    const codes = layers.map((layer) => layer.code);
    [codes[index], codes[target]] = [codes[target], codes[index]];
    setError('');
    try {
      applyLayers(await reorderTypeLayers(codes));
    } catch (err) {
      const message = describeError(err, tr('调整层级顺序失败', 'Could not reorder layers'));
      setError(message);
      toast.error(message);
    }
  };

  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        size="xl"
        title={tr('架构层级管理', 'Architecture layers')}
        footer={
          editor ? (
            <div className="flex justify-end gap-2">
              <Button variant="outline" type="button" onClick={() => setEditor(null)} disabled={saving}>
                {tr('取消', 'Cancel')}
              </Button>
              <Button variant="primary" type="button" onClick={() => void save()} disabled={saving}>
                {saving ? tr('保存中…', 'Saving…') : tr('保存', 'Save')}
              </Button>
            </div>
          ) : (
            <div className="flex justify-end">
              <Button variant="outline" type="button" onClick={onClose}>{tr('关闭', 'Close')}</Button>
            </div>
          )
        }
      >
        <div className="flex flex-col gap-3 text-xs text-text">
          <p className="text-text-muted">
            {tr(
              '层级用于模型关系、关系视图、实例链路和资源拓扑的分层展示；可新增、编辑名称与颜色、调整顺序和删除未被模型使用的层级。',
              'Layers control layering in model relations, relation views, lineage and topology. Add, edit names/colours, reorder, and delete layers not used by a model.',
            )}
          </p>
          {error && (
            <div role="alert" className="rounded-md border border-danger/40 bg-danger/5 px-3 py-2 text-danger [overflow-wrap:anywhere]">
              {error}
            </div>
          )}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[11px] text-text-faint">
              {tr(`共 ${layers.length} 个层级`, `${layers.length} layers`)}
            </span>
            <Button
              variant="outline"
              size="sm"
              type="button"
              onClick={startCreate}
              disabled={!canEdit || loading}
              className="inline-flex items-center gap-1.5"
            >
              <Plus size={12} aria-hidden="true" />
              {tr('新增层级', 'New layer')}
            </Button>
          </div>

          {editor && (
            <div className="rounded-lg border border-border bg-bg/50 p-3">
              <h3 className="mb-2 flex items-center gap-1.5 text-xs font-semibold">
                <Layers size={13} aria-hidden="true" />
                {editor.mode === 'create' ? tr('新增层级', 'New layer') : tr(`编辑层级 ${editor.code}`, `Edit layer ${editor.code}`)}
              </h3>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <Label htmlFor="cmdb-layer-code">{tr('层级编码', 'Layer code')}</Label>
                  <Input
                    id="cmdb-layer-code"
                    value={editor.code}
                    disabled={editor.mode === 'edit'}
                    placeholder="L8"
                    maxLength={16}
                    onChange={(event) => setEditor({ ...editor, code: event.target.value.toUpperCase() })}
                    className="mt-1 w-full font-mono"
                  />
                  <p className="mt-1 text-[11px] text-text-faint">
                    {tr('用于接口和模型字段，创建后不可修改。', 'Used in the API and model field; immutable after creation.')}
                  </p>
                </div>
                <div>
                  <Label htmlFor="cmdb-layer-name">{tr('名称', 'Name')}</Label>
                  <Input
                    id="cmdb-layer-name"
                    value={editor.name}
                    maxLength={64}
                    onChange={(event) => setEditor({ ...editor, name: event.target.value })}
                    className="mt-1 w-full"
                  />
                </div>
                <div>
                  <Label htmlFor="cmdb-layer-name-en">{tr('英文名称', 'English name')}</Label>
                  <Input
                    id="cmdb-layer-name-en"
                    value={editor.nameEn}
                    maxLength={64}
                    onChange={(event) => setEditor({ ...editor, nameEn: event.target.value })}
                    className="mt-1 w-full"
                  />
                </div>
              </div>
              <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
                {([
                  ['light', tr('浅色主题颜色', 'Light theme colour'), tr('浅色主题颜色 Hex', 'Light theme colour hex'), editor.color, (value: string) => setEditor({ ...editor, color: value })],
                  ['dark', tr('深色主题颜色', 'Dark theme colour'), tr('深色主题颜色 Hex', 'Dark theme colour hex'), editor.darkColor, (value: string) => setEditor({ ...editor, darkColor: value })],
                ] as const).map(([key, label, hexLabel, value, change]) => (
                  <div key={key}>
                    <Label htmlFor={`cmdb-layer-color-${key}`}>{label}</Label>
                    <div className="mt-1 flex items-center gap-2">
                      <Input
                        id={`cmdb-layer-color-${key}`}
                        type="color"
                        value={/^#[0-9a-fA-F]{6}$/.test(value) ? value : '#64748B'}
                        onChange={(event) => change(event.target.value)}
                        className="h-9 w-16 p-1"
                      />
                      <Input
                        aria-label={hexLabel}
                        value={value}
                        maxLength={7}
                        onChange={(event) => change(event.target.value)}
                        className="w-32 font-mono"
                      />
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="flex min-h-0 flex-col gap-2">
            {loading && layers.length === 0 ? (
              <p className="py-6 text-center text-text-muted">{tr('加载中…', 'Loading…')}</p>
            ) : layers.length === 0 ? (
              <p className="py-6 text-center text-text-muted">{tr('还没有配置层级', 'No layers configured')}</p>
            ) : layers.map((layer, index) => (
              <div
                key={layer.code}
                className={cn('cmdb-layer flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card p-2.5', editor?.originalCode === layer.code && 'ring-1 ring-accent/40')}
                data-layer={layer.code}
                style={{ '--cmdb-layer-color': layer.color } as CSSProperties}
              >
                <span
                  aria-hidden="true"
                  className="h-7 w-1.5 shrink-0 rounded-full"
                  style={{ backgroundColor: layer.color }}
                />
                <span
                  className="cmdb-layer-chip cmdb-layer"
                  data-layer={layer.code}
                >
                  {layer.code}
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium text-text">{layer.name}</span>
                  <span className="block truncate text-[11px] text-text-muted">{layer.name_en || '—'}</span>
                </span>
                <span className="hidden items-center gap-2 text-[11px] text-text-muted sm:flex">
                  <span className="inline-flex items-center gap-1">
                    <span className="h-3 w-3 rounded-sm border border-border" style={{ backgroundColor: layer.color }} aria-hidden="true" />
                    <code className="font-mono">{layer.color}</code>
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-3 w-3 rounded-sm border border-border" style={{ backgroundColor: layer.dark_color || layer.color }} aria-hidden="true" />
                    <code className="font-mono">{layer.dark_color || layer.color}</code>
                  </span>
                </span>
                <span className="flex shrink-0 items-center gap-0.5">
                  <Button
                    variant="plain"
                    size="sm"
                    type="button"
                    disabled={!canEdit || index === 0}
                    aria-label={tr(`上移 ${layer.name}`, `Move ${layer.name} up`)}
                    title={tr('上移', 'Move up')}
                    onClick={() => void move(index, -1)}
                    className="inline-flex size-7 items-center justify-center p-0 text-text-muted"
                  >
                    <ArrowUp size={13} aria-hidden="true" />
                  </Button>
                  <Button
                    variant="plain"
                    size="sm"
                    type="button"
                    disabled={!canEdit || index === layers.length - 1}
                    aria-label={tr(`下移 ${layer.name}`, `Move ${layer.name} down`)}
                    title={tr('下移', 'Move down')}
                    onClick={() => void move(index, 1)}
                    className="inline-flex size-7 items-center justify-center p-0 text-text-muted"
                  >
                    <ArrowDown size={13} aria-hidden="true" />
                  </Button>
                  <Button
                    variant="plain"
                    size="sm"
                    type="button"
                    disabled={!canEdit}
                    aria-label={tr(`编辑 ${layer.name}`, `Edit ${layer.name}`)}
                    title={tr('编辑', 'Edit')}
                    onClick={() => startEdit(layer)}
                    className="inline-flex size-7 items-center justify-center p-0 text-text-muted"
                  >
                    <Pencil size={13} aria-hidden="true" />
                  </Button>
                  <Button
                    variant="plain"
                    size="sm"
                    type="button"
                    disabled={!canEdit}
                    aria-label={tr(`删除 ${layer.name}`, `Delete ${layer.name}`)}
                    title={tr('删除', 'Delete')}
                    onClick={() => void remove(layer)}
                    className="inline-flex size-7 items-center justify-center p-0 text-danger hover:bg-danger/10"
                  >
                    <Trash2 size={13} aria-hidden="true" />
                  </Button>
                </span>
              </div>
            ))}
          </div>
        </div>
      </Modal>
      {dialog}
    </>
  );
}
