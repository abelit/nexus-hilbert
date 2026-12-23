import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { DatabaseZap, Loader2, RefreshCw, Save } from 'lucide-react';

import { Button, Chip, Input, Label } from '@/components/ui';
import { Switch } from '@/components/ui/Switch';
import {
  getInfraSyncSettings,
  updateInfraSyncSettings,
  type InfraSyncSettings,
} from '@/api/infraSync';
import { useI18n } from '@/i18n/locale';

const MIN_INTERVAL = 10;
const MAX_INTERVAL = 86400;

const MODEL_FIELDS: Array<{
  key: 'device_model' | 'k8s_cluster_model' | 'k8s_node_model';
  id: string;
  zh: string;
  en: string;
}> = [
  { key: 'device_model', id: 'infra-sync-device-model', zh: '主机模型', en: 'Host model' },
  { key: 'k8s_cluster_model', id: 'infra-sync-k8s-cluster-model', zh: 'K8s 集群模型', en: 'K8s cluster model' },
  { key: 'k8s_node_model', id: 'infra-sync-k8s-node-model', zh: 'K8s 节点模型', en: 'K8s node model' },
];

const EMPTY: InfraSyncSettings = {
  enabled: true,
  interval_seconds: 300,
  dry_run: false,
  device_model: 'host',
  k8s_cluster_model: 'k8s_cluster',
  k8s_node_model: 'k8s_node',
};

export default function SettingsInfraSync() {
  const { tr } = useI18n();
  const [settings, setSettings] = useState<InfraSyncSettings>(EMPTY);
  const [intervalText, setIntervalText] = useState('300');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const got = await getInfraSyncSettings();
      setSettings(got);
      setIntervalText(String(got.interval_seconds));
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const update = <K extends keyof InfraSyncSettings>(key: K, value: InfraSyncSettings[K]) => {
    setSettings((current) => ({ ...current, [key]: value }));
    setSaveError(null);
    setSaved(false);
  };

  const save = useCallback(async () => {
    const interval = Number(intervalText.trim());
    if (!Number.isInteger(interval) || interval < MIN_INTERVAL || interval > MAX_INTERVAL) {
      setSaveError(
        tr(
          `同步周期必须是 ${MIN_INTERVAL}–${MAX_INTERVAL} 秒之间的整数`,
          `Interval must be an integer between ${MIN_INTERVAL} and ${MAX_INTERVAL} seconds`,
        ),
      );
      return;
    }
    for (const field of MODEL_FIELDS) {
      const value = settings[field.key].trim();
      if (!value) {
        setSaveError(tr('模型标识不能为空', 'Model name is required'));
        return;
      }
      if (!/^[A-Za-z0-9_-]{1,64}$/.test(value)) {
        setSaveError(
          tr(
            '模型标识只能包含字母、数字、下划线和连字符，最长 64 个字符',
            'Model names may contain letters, digits, underscores and hyphens, up to 64 characters',
          ),
        );
        return;
      }
    }
    setSaving(true);
    setSaveError(null);
    setSaved(false);
    try {
      const next = await updateInfraSyncSettings({
        enabled: settings.enabled,
        interval_seconds: interval,
        dry_run: settings.dry_run,
        device_model: settings.device_model.trim(),
        k8s_cluster_model: settings.k8s_cluster_model.trim(),
        k8s_node_model: settings.k8s_node_model.trim(),
      });
      setSettings(next);
      setIntervalText(String(next.interval_seconds));
      setSaved(true);
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }, [intervalText, settings, tr]);

  const readiness = settings.models_ready ?? {};

  return (
    <div className="space-y-4">
      <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <DatabaseZap size={14} className="text-zinc-400" />
            <h2 className="text-sm font-medium text-zinc-100">{tr('基础设施同步到 CMDB', 'Infrastructure → CMDB sync')}</h2>
          </div>
          <Button type="button" variant="ghost" size="sm" onClick={() => void load()} disabled={loading || saving}>
            <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
            {tr('重新加载', 'Reload')}
          </Button>
        </div>
        <p className="text-xs leading-relaxed text-zinc-500">
          {tr(
            '控制独立连接器从 Manager 读取设备、Kubernetes 集群和节点快照，并以受控投影方式写入 CMDB。连接器会定期拉取此配置；模型、属性映射和字段所有权仍在 CMDB 模型配置中维护。',
            'Controls how the standalone connector reads device, Kubernetes cluster and node snapshots from the Manager and projects them into CMDB. The connector pulls this configuration periodically; models, attribute mappings and ownership are still managed in CMDB model configuration.',
          )}
        </p>
        <p className="mt-2 text-[11px] leading-relaxed text-zinc-600">
          {tr(
            '凭据（Access Key / Secret Key）不在设置页展示，由部署时注入的 Kubernetes Secret 提供。',
            'Credentials (Access Key / Secret Key) are never shown here; they are provided by the Kubernetes Secret injected at deployment time.',
          )}
        </p>
      </section>

      {loadError && (
        <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          {loadError}
        </div>
      )}

      <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        {loading ? (
          <div className="flex h-10 items-center text-xs text-zinc-500">
            <Loader2 size={13} className="mr-2 animate-spin" /> {tr('加载中…', 'Loading…')}
          </div>
        ) : (
          <div className="space-y-5">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <Label htmlFor="infra-sync-enabled">{tr('启用周期同步', 'Enable scheduled sync')}</Label>
                <p className="mt-1 text-[11px] leading-relaxed text-zinc-500">
                  {tr(
                    '关闭后暂停周期全量同步；管理员在设备或集群上触发的手动同步仍会执行。',
                    'When off, scheduled full sync pauses; manual syncs triggered by admins on a device or cluster still run.',
                  )}
                </p>
              </div>
              <Switch
                id="infra-sync-enabled"
                checked={settings.enabled}
                onCheckedChange={(checked) => update('enabled', checked)}
                aria-label={tr('启用周期同步', 'Enable scheduled sync')}
              />
            </div>

            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <Label htmlFor="infra-sync-dry-run">{tr('演练模式（dry-run）', 'Dry-run mode')}</Label>
                <p className="mt-1 text-[11px] leading-relaxed text-zinc-500">
                  {tr(
                    '开启后连接器只校验并返回预计变更，不写入 CMDB；适用于周期同步和手动同步。',
                    'When on, the connector validates and reports planned changes without writing CMDB; applies to both scheduled and manual sync.',
                  )}
                </p>
              </div>
              <Switch
                id="infra-sync-dry-run"
                checked={settings.dry_run}
                onCheckedChange={(checked) => update('dry_run', checked)}
                aria-label={tr('演练模式', 'Dry-run mode')}
              />
            </div>

            <div>
              <Label htmlFor="infra-sync-interval">{tr('同步周期（秒）', 'Sync interval (seconds)')}</Label>
              <Input
                id="infra-sync-interval"
                type="number"
                min={MIN_INTERVAL}
                max={MAX_INTERVAL}
                step={1}
                value={intervalText}
                onChange={(event) => {
                  setIntervalText(event.target.value);
                  setSaveError(null);
                  setSaved(false);
                }}
              />
              <p className="mt-1 text-[11px] leading-relaxed text-zinc-600">
                {tr(
                  `范围 ${MIN_INTERVAL}–${MAX_INTERVAL} 秒；默认 300 秒。连接器最长约 10 秒内感知配置变更。`,
                  `Range ${MIN_INTERVAL}–${MAX_INTERVAL} seconds; default 300. The connector picks up changes within about 10 seconds.`,
                )}
              </p>
            </div>

            <div>
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-xs font-medium text-zinc-200">{tr('目标模型映射', 'Target model mapping')}</h3>
                <Link to="/cmdb/models" className="text-[11px] text-indigo-300 hover:text-indigo-200">
                  {tr('前往 CMDB 模型配置', 'Open CMDB model configuration')}
                </Link>
              </div>
              <div className="grid gap-3 sm:grid-cols-3">
                {MODEL_FIELDS.map((field) => {
                  const ready = readiness[settings[field.key]];
                  return (
                    <div key={field.key} className="min-w-0">
                      <Label htmlFor={field.id}>{tr(field.zh, field.en)}</Label>
                      <Input
                        id={field.id}
                        value={settings[field.key]}
                        spellCheck={false}
                        autoComplete="off"
                        onChange={(event) => update(field.key, event.target.value)}
                      />
                      <div className="mt-1 min-h-[20px]">
                        {settings.models_ready_error ? (
                          <span className="text-[11px] text-amber-400">
                            {tr('CMDB 不可用，无法确认', 'CMDB unavailable; cannot verify')}
                          </span>
                        ) : ready === true ? (
                          <Chip tone="success" dense>{tr('模型已就绪', 'Model ready')}</Chip>
                        ) : ready === false ? (
                          <Chip tone="danger" dense>{tr('CMDB 中不存在该模型', 'Model missing in CMDB')}</Chip>
                        ) : null}
                      </div>
                    </div>
                  );
                })}
              </div>
              {settings.models_ready_error && (
                <p className="mt-2 text-[11px] leading-relaxed text-amber-400/90">
                  {tr(
                    '无法从 CMDB 读取模型列表（可能是地址未配置、网络不可达或当前会话缺少 cmdb:read 权限）。',
                    'Could not read models from CMDB (the URL may be unconfigured, CMDB unreachable, or the current session lacks cmdb:read).',
                  )}
                </p>
              )}
              <p className="mt-2 text-[11px] leading-relaxed text-zinc-600">
                {tr(
                  '模型需在 CMDB 中预先创建，并绑定 source_owned 字段；修改映射只影响后续投影，不会迁移已有 CI。',
                  'Models must exist in CMDB with source_owned attributes bound. Changing a mapping only affects future projections; existing CIs are not migrated.',
                )}
              </p>
            </div>

            {saveError && (
              <div role="alert" className="text-xs text-red-400">
                {saveError}
              </div>
            )}
            <div className="flex flex-wrap items-center gap-3">
              <Button type="button" variant="primary" disabled={saving || loading} onClick={() => void save()}>
                {saving ? <Loader2 size={13} className="mr-1.5 animate-spin" /> : <Save size={13} className="mr-1.5" />}
                {saving ? tr('保存中…', 'Saving…') : tr('保存', 'Save')}
              </Button>
              {saved && <span className="text-xs text-emerald-400">{tr('已保存', 'Saved')}</span>}
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
