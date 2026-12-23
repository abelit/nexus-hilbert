import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { ChevronDown, ChevronUp, DatabaseZap, Loader2, Plus, RefreshCw, Save, Trash2 } from 'lucide-react';

import { Button, Chip, Input, Label } from '@/components/ui';
import { Select } from '@/components/ui/Select';
import { Switch } from '@/components/ui/Switch';
import { listCITypes, listTypeAttributes, type CIType, type TypeAttributes } from '@/cmdb/api/citype';
import {
  getInfraSyncSettings,
  updateInfraSyncSettings,
  type InfraSyncFieldMapping,
  type InfraSyncSettings,
  type InfraSyncSourceMapping,
  type InfraSyncSourceSpec,
} from '@/api/infraSync';
import { useI18n } from '@/i18n/locale';

const MIN_INTERVAL = 10;
const MAX_INTERVAL = 86400;

const SOURCE_LABELS: Record<string, [string, string]> = {
  device: ['主机设备', 'Host devices'],
  network_device: ['网络设备', 'Network devices'],
  k8s_cluster: ['K8s 集群', 'K8s clusters'],
  k8s_node: ['K8s 节点', 'K8s nodes'],
};

const FIELD_LABELS: Record<string, [string, string]> = {
  name: ['名称', 'Name'],
  description: ['描述', 'Description'],
  hostname: ['主机名', 'Hostname'],
  environment: ['环境', 'Environment'],
  os: ['操作系统', 'OS'],
  os_version: ['系统版本', 'OS version'],
  arch: ['架构', 'Architecture'],
  kernel_version: ['内核版本', 'Kernel version'],
  ip_address: ['IP 地址', 'IP address'],
  cpu_count: ['CPU 核数', 'CPU count'],
  mem_total_bytes: ['内存容量', 'Memory total'],
  disk_total_bytes: ['磁盘容量', 'Disk total'],
  roles: ['角色', 'Roles'],
  device_kind: ['设备类型', 'Device kind'],
  vendor: ['厂商', 'Vendor'],
  model: ['型号', 'Model'],
  serial_number: ['序列号', 'Serial number'],
  management_address: ['管理地址', 'Management address'],
  sys_name: ['系统名称', 'System name'],
  sys_description: ['系统描述', 'System description'],
  snmp_engine_id: ['SNMP Engine ID', 'SNMP Engine ID'],
  lldp_chassis_id: ['LLDP Chassis ID', 'LLDP Chassis ID'],
  lldp_chassis_subtype: ['LLDP Chassis 子类型', 'LLDP chassis subtype'],
  bridge_base_mac: ['桥接 MAC', 'Bridge MAC'],
  cluster_uid: ['集群 UID', 'Cluster UID'],
  node_uid: ['节点 UID', 'Node UID'],
  node_name: ['节点名称', 'Node name'],
  provider_id: ['Provider ID', 'Provider ID'],
  kubelet_version: ['Kubelet 版本', 'Kubelet version'],
  capacity_json: ['容量 JSON', 'Capacity JSON'],
  allocatable_json: ['可分配量 JSON', 'Allocatable JSON'],
  version: ['版本', 'Version'],
  mode: ['模式', 'Mode'],
};

type AttrLoadState =
  | { status: 'loading' }
  | { status: 'ok'; data: TypeAttributes }
  | { status: 'error'; error: string };

function sourceLabel(sourceType: string, tr: (zh: string, en: string) => string): string {
  const labels = SOURCE_LABELS[sourceType];
  return labels ? tr(`${labels[0]} (${sourceType})`, `${labels[1]} (${sourceType})`) : sourceType;
}

function fieldLabel(key: string, tr: (zh: string, en: string) => string): string {
  const labels = FIELD_LABELS[key];
  return labels ? tr(`${labels[0]} (${key})`, `${labels[1]} (${key})`) : key;
}

function modelLabel(type: CIType): string {
  return type.alias && type.alias !== type.name ? `${type.alias} (${type.name})` : type.name;
}

function defaultSourceMapping(spec: InfraSyncSourceSpec): InfraSyncSourceMapping {
  return {
    source_type: spec.key,
    enabled: true,
    target_model: spec.default_target_model,
    fields: spec.fields.map((field) => ({ source: field.key, target: field.default_target })),
  };
}

export default function SettingsInfraSync() {
  const { tr } = useI18n();
  const [settings, setSettings] = useState<InfraSyncSettings | null>(null);
  const [intervalText, setIntervalText] = useState('300');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [cmdbTypes, setCmdbTypes] = useState<CIType[]>([]);
  const [cmdbError, setCmdbError] = useState<string | null>(null);
  const [modelAttrs, setModelAttrs] = useState<Record<string, AttrLoadState>>({});
  const requestedModels = useRef(new Set<string>());
  const [expandedSources, setExpandedSources] = useState<Set<string>>(() => new Set());
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    requestedModels.current = new Set();
    try {
      const got = await getInfraSyncSettings();
      setSettings(got);
      setIntervalText(String(got.interval_seconds));
      setModelAttrs({});
      setSaved(false);
      setSaveError(null);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  const loadCmdbTypes = useCallback(async () => {
    setCmdbError(null);
    try {
      const types = await listCITypes();
      setCmdbTypes(types);
    } catch (err) {
      setCmdbError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void load();
    void loadCmdbTypes();
  }, [load, loadCmdbTypes]);

  const sources = useMemo(() => settings?.sources ?? [], [settings]);
  const catalog = useMemo(() => settings?.source_catalog ?? [], [settings]);

  useEffect(() => {
    for (const source of sources) {
      const model = source.target_model.trim();
      if (!model || requestedModels.current.has(model) || modelAttrs[model]) continue;
      requestedModels.current.add(model);
      setModelAttrs((current) => ({ ...current, [model]: { status: 'loading' } }));
      void listTypeAttributes(model)
        .then((data) => {
          setModelAttrs((current) => ({ ...current, [model]: { status: 'ok', data } }));
        })
        .catch((err) => {
          setModelAttrs((current) => ({
            ...current,
            [model]: { status: 'error', error: err instanceof Error ? err.message : String(err) },
          }));
        });
    }
  }, [sources, modelAttrs]);

  const cmdbTypeNames = useMemo(() => new Set(cmdbTypes.map((type) => type.name)), [cmdbTypes]);

  const updateSource = useCallback((index: number, updater: (source: InfraSyncSourceMapping) => InfraSyncSourceMapping) => {
    setSettings((current) => {
      if (!current) return current;
      const nextSources = current.sources.map((source, i) => (i === index ? updater(source) : source));
      return { ...current, sources: nextSources };
    });
    setSaved(false);
    setSaveError(null);
  }, []);

  const updateField = (sourceIndex: number, fieldIndex: number, patch: Partial<InfraSyncFieldMapping>) => {
    updateSource(sourceIndex, (source) => ({
      ...source,
      fields: source.fields.map((field, i) => (i === fieldIndex ? { ...field, ...patch } : field)),
    }));
  };

  const addField = (sourceIndex: number) => {
    const source = sources[sourceIndex];
    const spec = catalog.find((item) => item.key === source.source_type);
    if (!spec) return;
    const used = new Set(source.fields.map((field) => field.source));
    const next = spec.fields.find((field) => !used.has(field.key));
    if (!next) return;
    updateSource(sourceIndex, (current) => ({
      ...current,
      fields: [...current.fields, { source: next.key, target: next.default_target }],
    }));
  };

  const removeField = (sourceIndex: number, fieldIndex: number) => {
    updateSource(sourceIndex, (source) => ({
      ...source,
      fields: source.fields.filter((_, i) => i !== fieldIndex),
    }));
  };

  const removeSource = (index: number) => {
    setSettings((current) => {
      if (!current) return current;
      return { ...current, sources: current.sources.filter((_, i) => i !== index) };
    });
    setSaved(false);
    setSaveError(null);
  };

  const toggleFields = (sourceType: string) => {
    setExpandedSources((current) => {
      const next = new Set(current);
      if (next.has(sourceType)) next.delete(sourceType);
      else next.add(sourceType);
      return next;
    });
  };

  const addSource = () => {
    const used = new Set(sources.map((source) => source.source_type));
    const spec = catalog.find((item) => !used.has(item.key));
    if (!spec) return;
    setSettings((current) => current ? { ...current, sources: [...current.sources, defaultSourceMapping(spec)] } : current);
    setSaved(false);
    setSaveError(null);
    setNotice(null);
  };

  const resetDefaults = () => {
    if (!settings || catalog.length === 0) return;
    setSettings({ ...settings, sources: catalog.map(defaultSourceMapping) });
    setExpandedSources(new Set());
    setSaved(false);
    setSaveError(null);
    setNotice(tr('已恢复默认模型与字段映射，保存后生效。', 'Default models and field mappings restored; save to apply.'));
  };

  const validateLocal = useCallback((): string | null => {
    if (!settings) return null;
    const seenSources = new Set<string>();
    for (const source of settings.sources) {
      if (seenSources.has(source.source_type)) {
        return tr(`基础设施模型 ${source.source_type} 被重复配置`, `Infrastructure model ${source.source_type} is configured more than once`);
      }
      seenSources.add(source.source_type);
      if (!source.target_model.trim()) {
        return tr('请为每个基础设施模型选择 CMDB 目标模型', 'Select a CMDB target model for every source model');
      }
      if (source.enabled && source.fields.length === 0) {
        return tr(`${sourceLabel(source.source_type, tr)} 至少需要一个字段映射`, `${sourceLabel(source.source_type, tr)} needs at least one field mapping`);
      }
      const seenSourcesFields = new Set<string>();
      const seenTargets = new Set<string>();
      for (const field of source.fields) {
        if (!field.source || !field.target.trim()) {
          return tr('字段映射的源字段和目标属性不能为空', 'Field mappings need both a source field and a target attribute');
        }
        if (seenSourcesFields.has(field.source)) {
          return tr(`源字段 ${field.source} 被重复映射`, `Source field ${field.source} is mapped more than once`);
        }
        seenSourcesFields.add(field.source);
        if (seenTargets.has(field.target.trim())) {
          return tr(`目标属性 ${field.target} 被重复映射`, `Target attribute ${field.target} is mapped more than once`);
        }
        seenTargets.add(field.target.trim());
      }
    }
    return null;
  }, [settings, tr]);

  const save = useCallback(async () => {
    if (!settings) return;
    const interval = Number(intervalText.trim());
    if (!Number.isInteger(interval) || interval < MIN_INTERVAL || interval > MAX_INTERVAL) {
      setSaveError(tr(
        `同步周期必须是 ${MIN_INTERVAL}–${MAX_INTERVAL} 秒之间的整数`,
        `Interval must be an integer between ${MIN_INTERVAL} and ${MAX_INTERVAL} seconds`,
      ));
      return;
    }
    const localError = validateLocal();
    if (localError) {
      setSaveError(localError);
      return;
    }
    setSaving(true);
    setSaveError(null);
    setSaved(false);
    setNotice(null);
    try {
      const next = await updateInfraSyncSettings({
        enabled: settings.enabled,
        interval_seconds: interval,
        dry_run: settings.dry_run,
        sources: settings.sources.map((source) => ({
          source_type: source.source_type,
          enabled: source.enabled,
          target_model: source.target_model.trim(),
          fields: source.fields.map((field) => ({ source: field.source, target: field.target.trim() })),
        })),
      });
      setSettings(next);
      setIntervalText(String(next.interval_seconds));
      setSaved(true);
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }, [intervalText, settings, tr, validateLocal]);

  const remainingSource = catalog.some((item) => !sources.some((existing) => existing.source_type === item.key));

  const sourceOptionsFor = (currentSourceType: string) => catalog.map((spec) => {
    const usedElsewhere = sources.some((source) => source.source_type === spec.key && source.source_type !== currentSourceType);
    return {
      value: spec.key,
      label: sourceLabel(spec.key, tr),
      disabled: usedElsewhere,
    };
  });

  const readinessFor = (source: InfraSyncSourceMapping) => {
    const model = source.target_model.trim();
    const spec = catalog.find((item) => item.key === source.source_type);
    const issues: string[] = [];
    if (!model) {
      return { ready: false, loading: false, uniqueAttribute: '', issues: [tr('请选择 CMDB 目标模型', 'Select a CMDB target model')] };
    }
    const modelState = modelAttrs[model];
    if (cmdbTypes.length > 0 && !cmdbTypeNames.has(model)) {
      issues.push(tr(`CMDB 中不存在模型 ${model}`, `Model ${model} does not exist in CMDB`));
    }
    if (!modelState || modelState.status === 'loading') {
      return { ready: false, loading: true, uniqueAttribute: '', issues };
    }
    if (modelState.status === 'error') {
      issues.push(tr(`无法读取模型属性：${modelState.error}`, `Could not load model attributes: ${modelState.error}`));
      return { ready: false, loading: false, uniqueAttribute: '', issues };
    }
    const attrs = modelState.data;
    const unique = attrs.unique;
    const uniqueAttr = attrs.attributes.find((attr) => attr.name === unique);
    if (!unique) {
      issues.push(tr('模型未设置唯一属性', 'The model has no unique attribute configured'));
    } else if (!uniqueAttr) {
      issues.push(tr(`唯一属性 ${unique} 未绑定到模型`, `Unique attribute ${unique} is not bound to the model`));
    } else if (uniqueAttr.ownership !== 'source_owned' && uniqueAttr.ownership !== 'system') {
      issues.push(tr(`唯一属性 ${unique} 的 ownership 必须是 source_owned 或 system`, `Unique attribute ${unique} must be owned by source_owned or system`));
    }
    const attrByName = new Map(attrs.attributes.map((attr) => [attr.name, attr]));
    const validSources = new Set((spec?.fields ?? []).map((field) => field.key));
    for (const field of source.fields) {
      if (!validSources.has(field.source)) {
        issues.push(tr(`源字段 ${field.source} 不可用`, `Source field ${field.source} is unavailable`));
        continue;
      }
      const target = field.target.trim();
      if (!target) continue;
      if (target === unique) {
        issues.push(tr(`目标属性 ${target} 是唯一属性，由系统自动写入`, `Target attribute ${target} is the unique attribute and is written automatically`));
        continue;
      }
      const attr = attrByName.get(target);
      if (!attr) {
        issues.push(tr(`模型 ${model} 缺少属性 ${target}`, `Model ${model} is missing attribute ${target}`));
        continue;
      }
      if (attr.ownership !== 'source_owned') {
        issues.push(tr(`属性 ${target} 的 ownership 必须是 source_owned（当前 ${attr.ownership || 'curated'}）`, `Attribute ${target} must be source_owned (currently ${attr.ownership || 'curated'})`));
      }
      if (attr.is_password || attr.is_link || attr.is_file || attr.is_computed || attr.has_compute_script) {
        issues.push(tr(`属性 ${target} 是敏感或计算属性，不能投影`, `Attribute ${target} is sensitive or computed`));
      }
    }
    const serverReadiness = settings?.source_readiness?.[source.source_type];
    if (serverReadiness && serverReadiness.target_model === model && serverReadiness.errors?.length) {
      for (const error of serverReadiness.errors) {
        if (!issues.includes(error)) issues.push(error);
      }
    }
    return { ready: issues.length === 0, loading: false, uniqueAttribute: unique, issues };
  };

  const sourceFieldOptions = (source: InfraSyncSourceMapping, rowIndex: number) => {
    const spec = catalog.find((item) => item.key === source.source_type);
    const current = source.fields[rowIndex]?.source ?? '';
    const usedElsewhere = new Set(source.fields.filter((_, i) => i !== rowIndex).map((field) => field.source));
    const options = (spec?.fields ?? []).map((field) => ({
      value: field.key,
      label: fieldLabel(field.key, tr),
      disabled: usedElsewhere.has(field.key),
    }));
    if (current && !options.some((option) => option.value === current)) {
      options.push({ value: current, label: current, disabled: false });
    }
    return options;
  };

  const targetAttrOptions = (source: InfraSyncSourceMapping, rowIndex: number) => {
    const model = source.target_model.trim();
    const state = modelAttrs[model];
    const current = source.fields[rowIndex]?.target ?? '';
    const usedElsewhere = new Set(source.fields.filter((_, i) => i !== rowIndex).map((field) => field.target));
    const options: Array<{ value: string; label: string; disabled?: boolean }> = [];
    if (state?.status === 'ok') {
      const unique = state.data.unique;
      for (const attr of state.data.attributes) {
        if (attr.name === unique || attr.is_unique) continue;
        const eligible = attr.ownership === 'source_owned' && !attr.is_password && !attr.is_link && !attr.is_file && !attr.is_computed && !attr.has_compute_script;
        if (!eligible) continue;
        options.push({
          value: attr.name,
          label: attr.alias && attr.alias !== attr.name ? `${attr.alias} (${attr.name})` : attr.name,
          disabled: usedElsewhere.has(attr.name),
        });
      }
    }
    if (current && !options.some((option) => option.value === current)) {
      options.push({ value: current, label: tr(`${current}（模型未就绪或不可用）`, `${current} (missing or unavailable)`), disabled: true });
    }
    return options;
  };

  if (loading && !settings) {
    return (
      <div className="flex h-32 items-center justify-center text-sm text-zinc-500">
        <Loader2 size={14} className="mr-2 animate-spin" /> {tr('加载中…', 'Loading…')}
      </div>
    );
  }

  if (loadError || !settings) {
    return (
      <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
        {loadError ?? tr('无法加载设置', 'Could not load settings')}
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <DatabaseZap size={14} className="text-zinc-400" />
            <h2 className="text-sm font-medium text-zinc-100">{tr('基础设施同步到 CMDB', 'Infrastructure → CMDB sync')}</h2>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="ghost" size="sm" onClick={resetDefaults} disabled={saving || catalog.length === 0}>
              {tr('恢复默认映射', 'Restore defaults')}
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={() => void load()} disabled={loading || saving}>
              <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
              {tr('重新加载', 'Reload')}
            </Button>
          </div>
        </div>
        <p className="text-xs leading-relaxed text-zinc-500">
          {tr(
            '为每个基础设施模型选择目标 CMDB 模型并配置字段映射。连接器会定期拉取配置并仅发送已映射的字段；模型唯一属性由系统自动写入，无需映射。',
            'Choose a target CMDB model and configure field mappings for each infrastructure model. The connector pulls this configuration periodically and sends only mapped fields; the model unique attribute is written automatically.',
          )}
        </p>
        <p className="mt-2 text-[11px] leading-relaxed text-zinc-600">
          {tr(
            '凭据（Access Key / Secret Key）不在设置页展示，由部署时注入的 Kubernetes Secret 提供。',
            'Credentials (Access Key / Secret Key) are never shown here; they are provided by the Kubernetes Secret injected at deployment time.',
          )}
        </p>
      </section>

      {cmdbError && (
        <div role="alert" className="rounded-lg border border-amber-500/20 bg-amber-500/10 px-3 py-2 text-xs text-amber-300">
          {tr('无法读取 CMDB 模型列表：', 'Could not load the CMDB model list: ')}{cmdbError}
        </div>
      )}

      <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <div className="space-y-5">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0">
              <Label htmlFor="infra-sync-enabled">{tr('启用周期同步', 'Enable scheduled sync')}</Label>
              <p className="mt-1 text-[11px] leading-relaxed text-zinc-500">
                {tr(
                  '关闭后暂停周期同步；管理员在设备或集群上触发的手动同步仍会执行。',
                  'When off, scheduled sync pauses; manual syncs triggered by admins on a device or cluster still run.',
                )}
              </p>
            </div>
            <Switch
              id="infra-sync-enabled"
              checked={settings.enabled}
              onCheckedChange={(checked) => {
                setSettings({ ...settings, enabled: checked });
                setSaved(false);
                setSaveError(null);
              }}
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
              onCheckedChange={(checked) => {
                setSettings({ ...settings, dry_run: checked });
                setSaved(false);
                setSaveError(null);
              }}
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
        </div>
      </section>

      {settings.sources.length === 0 && (
        <section className="rounded-xl border border-dashed border-zinc-800 bg-zinc-900/20 p-5 text-center">
          <p className="text-sm text-zinc-300">{tr('尚未配置任何基础设施模型映射', 'No infrastructure model mapping configured')}</p>
          <p className="mt-1 text-xs text-zinc-500">{tr('添加一个基础设施模型并选择目标 CMDB 模型。', 'Add an infrastructure model and choose its target CMDB model.')}</p>
          <Button type="button" variant="primary" size="sm" className="mt-3" onClick={addSource} disabled={catalog.length === 0}>
            <Plus size={13} /> {tr('添加映射', 'Add mapping')}
          </Button>
        </section>
      )}

      <div className="space-y-4">
        {settings.sources.map((source, sourceIndex) => {
          const readiness = readinessFor(source);
          const spec = catalog.find((item) => item.key === source.source_type);
          const sourceName = sourceLabel(source.source_type, tr);
          const modelOptions = cmdbTypes.map((type) => ({ value: type.name, label: modelLabel(type) }));
          if (source.target_model && !modelOptions.some((option) => option.value === source.target_model)) {
            modelOptions.unshift({
              value: source.target_model,
              label: tr(`${source.target_model}（CMDB 中未找到）`, `${source.target_model} (not found in CMDB)`),
            });
          }
          const canAddField = Boolean(spec && source.fields.length < spec.fields.length);
          const fieldsExpanded = expandedSources.has(source.source_type);
          const fieldsRegionID = `infra-sync-fields-${sourceIndex}`;
          return (
            <section key={`${sourceIndex}-${source.source_type}`} className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-4 sm:p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="grid min-w-0 flex-1 gap-3 sm:grid-cols-2">
                  <div className="min-w-0">
                    <Label>{tr('基础设施模型', 'Infrastructure model')}</Label>
                    <Select
                      className="mt-1 w-full"
                      aria-label={`${tr('基础设施模型', 'Infrastructure model')} ${sourceIndex + 1}`}
                      value={source.source_type}
                      onValueChange={(next) => {
                        if (next === source.source_type) return;
                        const nextSpec = catalog.find((item) => item.key === next);
                        updateSource(sourceIndex, () => nextSpec ? defaultSourceMapping(nextSpec) : { ...source, source_type: next });
                      }}
                      options={sourceOptionsFor(source.source_type)}
                    />
                  </div>
                  <div className="min-w-0">
                    <Label>{tr('目标 CMDB 模型', 'Target CMDB model')}</Label>
                    <Select
                      className="mt-1 w-full"
                      aria-label={`${sourceName} ${tr('目标 CMDB 模型', 'target CMDB model')}`}
                      value={source.target_model}
                      onValueChange={(next) => updateSource(sourceIndex, (current) => ({ ...current, target_model: next }))}
                      options={modelOptions}
                      placeholder={tr('选择 CMDB 模型', 'Select a CMDB model')}
                      searchable={modelOptions.length > 10}
                    />
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-2 pt-1 sm:pt-5">
                  <Label className="flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                    <Switch
                      checked={source.enabled}
                      onCheckedChange={(checked) => updateSource(sourceIndex, (current) => ({ ...current, enabled: checked }))}
                      aria-label={tr(`启用 ${sourceName} 同步`, `Enable ${sourceName} sync`)}
                    />
                    {tr('启用', 'Enabled')}
                  </Label>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    aria-label={tr(`移除 ${sourceName} 映射`, `Remove ${sourceName} mapping`)}
                    onClick={() => removeSource(sourceIndex)}
                    className="text-zinc-400 hover:text-red-300"
                  >
                    <Trash2 size={14} />
                  </Button>
                </div>
              </div>

              <div className="mt-3 flex flex-wrap items-center gap-2">
                {readiness.loading ? (
                  <span className="inline-flex items-center gap-1.5 text-[11px] text-zinc-400">
                    <Loader2 size={12} className="animate-spin" /> {tr('检查模型字段中…', 'Checking model fields…')}
                  </span>
                ) : readiness.ready ? (
                  <Chip tone="success" dense>{tr('模型与字段映射已就绪', 'Model and field mapping ready')}</Chip>
                ) : (
                  <Chip tone={source.enabled ? 'danger' : 'warning'} dense>{tr('映射待修正', 'Mapping needs attention')}</Chip>
                )}
                {readiness.uniqueAttribute && (
                  <span className="text-[11px] text-zinc-500">
                    {tr(`唯一属性：${readiness.uniqueAttribute}（自动写入）`, `Unique attribute: ${readiness.uniqueAttribute} (auto-written)`)}
                  </span>
                )}
                {!cmdbError && source.target_model && !cmdbTypeNames.has(source.target_model) && cmdbTypes.length > 0 && (
                  <span className="text-[11px] text-amber-400">{tr('目标模型不在 CMDB 模型列表中', 'Target model is not in the CMDB model list')}</span>
                )}
              </div>
              {!readiness.loading && readiness.issues.length > 0 && (
                <ul className="mt-2 space-y-1 text-[11px] leading-4 text-red-300/90">
                  {readiness.issues.slice(0, 6).map((issue, i) => (
                    <li key={`${issue}-${i}`}>• {issue}</li>
                  ))}
                </ul>
              )}

              <div className="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-zinc-800/60 bg-zinc-950/20 px-3 py-2.5">
                <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs">
                  <span className="font-medium text-zinc-200">{tr('字段映射', 'Field mapping')}</span>
                  <span className="text-zinc-500">
                    {tr(`已配置 ${source.fields.length} 个字段`, `${source.fields.length} field(s) configured`)}
                  </span>
                </div>
                <Button
                  type="button"
                  variant="subtle"
                  size="sm"
                  aria-expanded={fieldsExpanded}
                  aria-controls={fieldsRegionID}
                  onClick={() => toggleFields(source.source_type)}
                >
                  {fieldsExpanded ? <ChevronUp size={13} /> : <ChevronDown size={13} />}
                  {fieldsExpanded ? tr('收起字段映射', 'Hide field mapping') : tr('查看字段映射', 'View field mapping')}
                </Button>
              </div>
              {fieldsExpanded && (
                <div id={fieldsRegionID} className="mt-3">
                  <div className="mb-2 flex flex-wrap items-center justify-end gap-2">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => addField(sourceIndex)}
                      disabled={!canAddField}
                    >
                      <Plus size={13} /> {tr('添加字段映射', 'Add field mapping')}
                    </Button>
                  </div>
                  {source.fields.length === 0 ? (
                    <p className="rounded-lg border border-dashed border-zinc-800 px-3 py-4 text-center text-[11px] text-zinc-500">
                      {tr('还没有字段映射；至少添加一个基础设施字段。', 'No field mappings yet; add at least one infrastructure field.')}
                    </p>
                  ) : (
                    <div className="space-y-2">
                      {source.fields.map((field, fieldIndex) => (
                        <div
                          key={`${fieldIndex}-${field.source}`}
                          className="grid grid-cols-1 gap-2 rounded-lg border border-zinc-800/60 bg-zinc-950/20 p-2.5 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] sm:items-center"
                        >
                          <Select
                            className="w-full"
                            aria-label={tr(`第 ${fieldIndex + 1} 行源字段`, `Row ${fieldIndex + 1} source field`)}
                            value={field.source}
                            onValueChange={(next) => updateField(sourceIndex, fieldIndex, { source: next })}
                            options={sourceFieldOptions(source, fieldIndex)}
                            placeholder={tr('选择基础设施字段', 'Select source field')}
                            searchable={sourceFieldOptions(source, fieldIndex).length > 10}
                          />
                          <span className="hidden text-center text-zinc-600 sm:block" aria-hidden>→</span>
                          <span className="text-[11px] text-zinc-500 sm:hidden">{tr('映射到 CMDB 属性', 'Maps to CMDB attribute')}</span>
                          <Select
                            className="w-full"
                            aria-label={tr(`第 ${fieldIndex + 1} 行目标属性`, `Row ${fieldIndex + 1} target attribute`)}
                            value={field.target}
                            onValueChange={(next) => updateField(sourceIndex, fieldIndex, { target: next })}
                            options={targetAttrOptions(source, fieldIndex)}
                            placeholder={
                              modelAttrs[source.target_model.trim()]?.status === 'ok'
                                ? tr('选择 CMDB 属性', 'Select CMDB attribute')
                                : tr('先选择可用的 CMDB 模型', 'Select an available CMDB model first')
                            }
                            searchable={targetAttrOptions(source, fieldIndex).length > 10}
                          />
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            aria-label={tr(`删除第 ${fieldIndex + 1} 行字段映射`, `Remove field mapping row ${fieldIndex + 1}`)}
                            onClick={() => removeField(sourceIndex, fieldIndex)}
                            className="justify-self-start text-zinc-400 hover:text-red-300 sm:justify-self-center"
                          >
                            <Trash2 size={14} />
                          </Button>
                        </div>
                      ))}
                    </div>
                  )}
                  <p className="mt-2 text-[11px] leading-relaxed text-zinc-600">
                    {tr(
                      '只有 ownership 为 source_owned 的非敏感、非计算属性可被投影；唯一属性由系统自动写入，不在此配置。',
                      'Only non-sensitive, non-computed attributes with source_owned ownership can be projected; the unique attribute is written automatically and is not configured here.',
                    )}
                  </p>
                </div>
              )}
            </section>
          );
        })}
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="subtle" size="sm" onClick={addSource} disabled={!settings || !remainingSource}>
          <Plus size={13} /> {tr('添加基础设施模型映射', 'Add infrastructure model mapping')}
        </Button>
        <Link to="/cmdb/models" className="text-[11px] text-indigo-300 hover:text-indigo-200">
          {tr('前往 CMDB 模型配置', 'Open CMDB model configuration')}
        </Link>
      </div>

      <section className="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        {saveError && (
          <div role="alert" className="mb-3 text-xs text-red-400">
            {saveError}
          </div>
        )}
        {notice && <div className="mb-3 text-xs text-amber-300">{notice}</div>}
        {settings.models_ready_error && (
          <div className="mb-3 text-[11px] text-amber-400">
            {tr(
              '无法从 CMDB 读取模型列表（可能是地址未配置、网络不可达或当前会话缺少 cmdb:read 权限）。',
              'Could not read models from CMDB (the URL may be unconfigured, CMDB unreachable, or the current session lacks cmdb:read).',
            )}
          </div>
        )}
        <div className="flex flex-wrap items-center gap-3">
          <Button type="button" variant="primary" disabled={saving || loading} onClick={() => void save()}>
            {saving ? <Loader2 size={13} className="mr-1.5 animate-spin" /> : <Save size={13} className="mr-1.5" />}
            {saving ? tr('保存中…', 'Saving…') : tr('保存', 'Save')}
          </Button>
          {saved && <span className="text-xs text-emerald-400">{tr('已保存', 'Saved')}</span>}
        </div>
      </section>
    </div>
  );
}
