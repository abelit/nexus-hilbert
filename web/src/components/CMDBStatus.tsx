import { useEffect, useMemo, useState } from 'react';
import { Loader2, RefreshCw } from 'lucide-react';

import { Button } from '@/components/ui';
import { Chip } from '@/components/ui/Chip';
import { Hint } from '@/components/ui/Tooltip';
import { requestInfraSync, type CMDBStatus, type InfraSyncTargetType } from '@/api/infraSync';
import { useI18n } from '@/i18n/locale';
import { relativeTime } from '@/lib/format';
import { cn } from '@/lib/cn';

type Tone = 'default' | 'success' | 'warning' | 'danger' | 'info' | 'accent';

const REASON_LABELS: Record<string, [string, string]> = {
  applied: ['已写入 CMDB', 'Written to CMDB'],
  unchanged: ['无字段变更', 'No attribute changes'],
  queued: ['等待连接器处理', 'Waiting for connector'],
  running: ['连接器正在处理', 'Connector is processing'],
  entity_not_found: ['源实体不存在', 'Source entity not found'],
  entity_deleted: ['源实体已删除', 'Source entity was deleted'],
  item_invalid: ['字段无法映射', 'Fields cannot be mapped'],
  invalid_value: ['属性值无效', 'Invalid attribute value'],
  canonical_key_exists: ['唯一标识已被占用', 'Canonical key already exists'],
  stale_observation: ['观测时间早于已同步数据', 'Observation is older than synced data'],
  model_mismatch: ['CMDB 模型不匹配', 'CMDB model mismatch'],
  mapped_ci_missing: ['映射的 CI 已不存在', 'Mapped CI no longer exists'],
  identity_suppressed: ['CMDB 中的 CI 已被手工删除；自动同步不会重建，点击“同步到 CMDB”可显式重建', 'The CMDB CI was manually deleted; automatic sync will not recreate it. Click Sync to CMDB to recreate it explicitly'],
  required_attribute_missing: ['缺少必填属性', 'Required attribute missing'],
  required_attribute_empty: ['必填属性为空', 'Required attribute is empty'],
  cmdb_unavailable: ['CMDB 暂不可用', 'CMDB unavailable'],
  cmdb_not_configured: ['未配置 CMDB 地址', 'CMDB URL not configured'],
  dry_run: ['演练模式，未写入 CMDB', 'Dry-run mode; nothing written'],
};

function statePresentation(status: CMDBStatus, tr: (zh: string, en: string) => string): { label: string; tone: Tone; dot: string } {
  switch (status.state) {
    case 'synced':
      return { label: tr('已同步', 'Synced'), tone: 'success', dot: 'bg-emerald-500' };
    case 'pending':
      return { label: tr('排队中', 'Queued'), tone: 'info', dot: 'bg-sky-500' };
    case 'syncing':
      return { label: tr('同步中', 'Syncing'), tone: 'info', dot: 'bg-sky-500' };
    case 'conflict':
      return { label: tr('冲突', 'Conflict'), tone: 'warning', dot: 'bg-amber-500' };
    case 'rejected':
      return { label: tr('已拒绝', 'Rejected'), tone: 'danger', dot: 'bg-red-500' };
    case 'failed':
      return { label: tr('同步失败', 'Failed'), tone: 'danger', dot: 'bg-red-500' };
    case 'dry_run':
      return { label: tr('演练通过', 'Dry run'), tone: 'info', dot: 'bg-sky-500' };
    case 'suppressed':
      return { label: tr('已抑制', 'Suppressed'), tone: 'default', dot: 'bg-zinc-500' };
    case 'retired':
      return { label: tr('已归档', 'Retired'), tone: 'default', dot: 'bg-zinc-500' };
    case 'unavailable':
      return { label: tr('状态不可用', 'Status unavailable'), tone: 'warning', dot: 'bg-amber-500' };
    default:
      return { label: tr('未同步', 'Not synced'), tone: 'default', dot: 'bg-zinc-500' };
  }
}

function reasonLabel(reason: string | undefined, tr: (zh: string, en: string) => string): string {
  if (!reason) return '';
  if (reason.startsWith('dry-run: ')) {
    const inner = reasonLabel(reason.slice('dry-run: '.length), tr);
    return tr(`演练模式：${inner}`, `Dry-run: ${inner}`);
  }
  const mapped = REASON_LABELS[reason];
  return mapped ? tr(mapped[0], mapped[1]) : reason;
}

function statusDetail(status: CMDBStatus, tr: (zh: string, en: string) => string): string {
  const lines: string[] = [];
  lines.push(tr(`CMDB 状态：${statePresentation(status, tr).label}`, `CMDB status: ${statePresentation(status, tr).label}`));
  if (status.ci_id) lines.push(tr(`CI ID：${status.ci_id}`, `CI ID: ${status.ci_id}`));
  const reason = reasonLabel(status.reason, tr);
  if (reason) lines.push(tr(`原因：${reason}`, `Reason: ${reason}`));
  const syncedAt = status.last_synced_at || status.observed_at;
  if (syncedAt) lines.push(tr(`最近同步：${relativeTime(syncedAt)}`, `Last synced: ${relativeTime(syncedAt)}`));
  return lines.join(' · ');
}

export function CMDBStatusChip({
  status,
  dense,
  className,
}: {
  status?: CMDBStatus | null;
  dense?: boolean;
  className?: string;
}) {
  const { tr } = useI18n();
  if (!status) return null;
  const view = statePresentation(status, tr);
  return (
    <Hint content={statusDetail(status, tr)}>
      <Chip tone={view.tone} dense={dense} className={cn('shrink-0 gap-1', className)}>
        <span className={cn('h-1.5 w-1.5 rounded-full', view.dot)} aria-hidden />
        {view.label}
      </Chip>
    </Hint>
  );
}

export function CMDBStatusActions({
  status,
  targetType,
  targetId,
  entityLabel,
  canSync,
  compact,
  onRequested,
  className,
}: {
  status?: CMDBStatus | null;
  targetType: InfraSyncTargetType;
  targetId: number;
  entityLabel?: string;
  canSync: boolean;
  compact?: boolean;
  onRequested?: () => void;
  className?: string;
}) {
  const { tr } = useI18n();
  const [requesting, setRequesting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [localStatus, setLocalStatus] = useState<CMDBStatus | null>(null);

  useEffect(() => {
    if (!localStatus) return;
    if (status?.request_id && localStatus.request_id && status.request_id === localStatus.request_id) {
      setLocalStatus(null);
    }
  }, [localStatus, status]);

  const shown = useMemo(() => {
    if (!localStatus) return status ?? null;
    if (!status) return localStatus;
    return { ...status, ...localStatus };
  }, [localStatus, status]);

  const busy = requesting || shown?.state === 'pending' || shown?.state === 'syncing';

  async function requestSync() {
    if (busy || !canSync) return;
    setRequesting(true);
    setError(null);
    try {
      const req = await requestInfraSync(targetType, targetId);
      setLocalStatus({
        state: req.status === 'running' ? 'syncing' : 'pending',
        reason: 'queued',
        request_id: req.id,
        ci_id: shown?.ci_id,
        last_synced_at: shown?.last_synced_at,
      });
      onRequested?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setRequesting(false);
    }
  }

  const label = entityLabel ? tr(`同步 ${entityLabel} 到 CMDB`, `Sync ${entityLabel} to CMDB`) : tr('同步到 CMDB', 'Sync to CMDB');

  return (
    <div className={cn('flex flex-wrap items-center gap-2', className)}>
      {shown && <CMDBStatusChip status={shown} />}
      {canSync && (
        <Hint content={label}>
          <Button
            type="button"
            variant="subtle"
            size="sm"
            aria-label={label}
            disabled={busy}
            onClick={() => void requestSync()}
            className={compact ? 'inline-flex items-center justify-center px-1.5' : 'inline-flex items-center gap-1.5'}
          >
            {busy ? <Loader2 size={13} className="animate-spin" /> : <RefreshCw size={13} />}
            {!compact && (busy ? tr('同步中…', 'Syncing…') : tr('同步到 CMDB', 'Sync to CMDB'))}
          </Button>
        </Hint>
      )}
      {error && (
        <span role="alert" className="max-w-[260px] text-[11px] leading-4 text-red-400">
          {error}
        </span>
      )}
    </div>
  );
}
