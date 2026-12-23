import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Copy, KeyRound, Plus, RefreshCw } from 'lucide-react';
import {
  Button,
  Card,
  Checkbox,
  Chip,
  EmptyStateCard,
  Input,
  Label,
  PaginationFooter,
  Select,
} from '@/components/ui';
import { Modal } from '@/components/Modal';
import { useDialogs } from '@/components/ui/useDialogs';
import { useI18n } from '@/i18n/locale';
import {
  createAccessKey,
  deleteAccessKey,
  listAccessKeys,
  updateAccessKey,
  type AccessKey,
  type AccessKeyList,
} from '@/api/accessKeys';

// Only resources that appear in the machine-callable scope catalog are mapped;
// unknown modules fall back to their raw name so a catalog addition still
// renders rather than disappearing.
const RESOURCE_LABELS: Record<string, [string, string]> = {
  'agent-traces': ['Agent 观测', 'Agent observability'],
  agents: ['Agent 与会话', 'Agents and sessions'],
  'alert-rules': ['告警规则', 'Alert rules'],
  alerts: ['告警处理', 'Incidents'],
  apm: ['应用性能', 'APM'],
  cmdb: ['CMDB 资源', 'CMDB resources'],
  devices: ['设备', 'Devices'],
  edges: ['Edge 与升级', 'Edges and upgrades'],
  flows: ['工作流', 'Workflows'],
  iam: ['用户与组织', 'Users and organizations'],
  im: ['即时通信', 'Messaging'],
  integrations: ['集成配置', 'Integrations'],
  'infra-sync': ['基础设施同步', 'Infrastructure sync'],
  k8s: ['Kubernetes', 'Kubernetes'],
  knowledge: ['知识与代码库', 'Knowledge and source'],
  logs: ['日志', 'Logs'],
  marketplace: ['扩展市场', 'Marketplace'],
  metrics: ['指标', 'Metrics'],
  monitor: ['监控面板', 'Monitor panels'],
  network: ['网络设备', 'Network devices'],
  notifications: ['通知渠道', 'Notification channels'],
  'operator-runs': ['运维执行', 'Operator runs'],
  'packet-captures': ['抓包', 'Packet captures'],
  pages: ['页面', 'Pages'],
  profiles: ['性能剖析', 'Profiles'],
  reports: ['报告与任务', 'Reports and tasks'],
  skills: ['技能', 'Skills'],
  system: ['健康与版本', 'Health and version'],
  topology: ['拓扑', 'Topology'],
  traces: ['链路', 'Traces'],
};

const ACTION_ORDER = ['read', 'write', 'delete', 'execute'];
const ACTION_LABELS: Record<string, [string, string]> = {
  read: ['读取', 'Read'],
  write: ['修改', 'Write'],
  delete: ['删除', 'Delete'],
  execute: ['执行', 'Execute'],
};

const resourceLabel = (resource: string): [string, string] =>
  RESOURCE_LABELS[resource] ?? [resource, resource];

const actionLabel = (action: string): [string, string] =>
  ACTION_LABELS[action] ?? [action, action];

// Group the server-provided scopes by resource, keeping the default cmdb
// group first so the pre-selected scope is visible without scrolling.
function groupScopes(scopes: string[]): [string, string[]][] {
  const groups = new Map<string, string[]>();
  for (const scope of scopes) {
    const resource = scope.split(':')[0] || scope;
    const bucket = groups.get(resource);
    if (bucket) bucket.push(scope);
    else groups.set(resource, [scope]);
  }
  return [...groups.entries()]
    .map(([resource, items]) => [
      resource,
      items.sort(
        (a, b) => ACTION_ORDER.indexOf(a.split(':')[1]) - ACTION_ORDER.indexOf(b.split(':')[1]),
      ),
    ] as [string, string[]])
    .sort(([a], [b]) => (a === 'cmdb' ? -1 : b === 'cmdb' ? 1 : a.localeCompare(b)));
}

type CreatedSecret = { access_key: string; secret_key: string };

// Convert an ISO timestamp to the local-time value a datetime-local input
// expects, so editing an existing key shows its actual expiry.
function toLocalInput(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return '';
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}`;
}

export default function AccessKeysPage() {
  const { tr } = useI18n();
  const { confirmAction, dialog } = useDialogs();
  const [data, setData] = useState<AccessKeyList | null>(null);
  const [page, setPage] = useState(0);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<AccessKey | null>(null);
  const [created, setCreated] = useState<CreatedSecret | null>(null);
  const [name, setName] = useState('');
  const [scopes, setScopes] = useState<string[]>(['cmdb:read']);
  const [expiry, setExpiry] = useState('never');
  const [customExpiry, setCustomExpiry] = useState('');
  const [formError, setFormError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(await listAccessKeys(page));
      setError('');
    } catch {
      setError(tr('读取失败，请重试。', 'Could not load access keys. Try again.'));
    } finally {
      setLoading(false);
    }
  }, [page, tr]);
  useEffect(() => {
    void load();
  }, [load]);

  const availableScopes = data?.scopes ?? [];
  const groups = groupScopes(availableScopes);
  const allSelected =
    availableScopes.length > 0 && availableScopes.every((scope) => scopes.includes(scope));

  const startCreate = () => {
    setEditing(null);
    setName('');
    setScopes(availableScopes.includes('cmdb:read') ? ['cmdb:read'] : availableScopes.slice(0, 1));
    setExpiry('never');
    setCustomExpiry('');
    setFormError('');
    setNotice('');
    setFormOpen(true);
  };

  // Editing reuses the create form. The secret key is never rotated or
  // re-displayed: only the name, scopes and expiry are updated.
  const startEdit = (key: AccessKey) => {
    setEditing(key);
    setName(key.name);
    setScopes(key.scopes.filter((scope) => availableScopes.includes(scope)));
    if (key.expires_at) {
      setExpiry('custom');
      setCustomExpiry(toLocalInput(key.expires_at));
    } else {
      setExpiry('never');
      setCustomExpiry('');
    }
    setFormError('');
    setNotice('');
    setCreated(null);
    setFormOpen(true);
  };

  const closeForm = () => {
    if (busy) return;
    setFormOpen(false);
    setEditing(null);
  };

  const toggle = (scope: string, checked: boolean) =>
    setScopes((current) => {
      if (checked) {
        const next = new Set([...current, scope]);
        // A write scope is useless without its module read scope.
        const resource = scope.split(':')[0];
        if (!scope.endsWith(':read') && availableScopes.includes(`${resource}:read`)) {
          next.add(`${resource}:read`);
        }
        return [...next].filter((value) => availableScopes.includes(value));
      }
      const resource = scope.split(':')[0];
      return current.filter(
        (value) =>
          value !== scope &&
          !(scope.endsWith(':read') && value.split(':')[0] === resource),
      );
    });

  const copy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setNotice(tr('已复制', 'Copied'));
    } catch {
      setNotice(tr('复制失败，请手动选择并复制。', 'Copy failed. Select and copy the text manually.'));
    }
  };

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;
    let expiresAt: string | null = null;
    if (expiry !== 'never') {
      const at =
        expiry === 'custom'
          ? new Date(customExpiry)
          : new Date(Date.now() + Number(expiry) * 86400000);
      if (!Number.isFinite(at.getTime()) || at.getTime() <= Date.now()) {
        setFormError(tr('请选择未来的到期时间。', 'Choose a future expiry time.'));
        return;
      }
      expiresAt = at.toISOString();
    }
    if (!name.trim() || scopes.length === 0) return;
    const isEdit = editing !== null;
    setBusy(true);
    setFormError('');
    setNotice('');
    try {
      const input = { name: name.trim(), scopes, expires_at: expiresAt };
      if (editing) {
        await updateAccessKey(editing.public_id, input);
        setFormOpen(false);
        setEditing(null);
        setNotice(tr('修改已保存。', 'Changes saved.'));
        await load();
      } else {
        const result = await createAccessKey(input);
        setCreated({ access_key: result.access_key, secret_key: result.secret_key });
        setFormOpen(false);
        await load();
      }
    } catch {
      setFormError(
        isEdit
          ? tr(
              '保存失败，请检查输入和权限后重试。',
              'Could not save access key. Check input and permissions, then retry.',
            )
          : tr(
              '创建失败，请检查输入和权限后重试。',
              'Could not create access key. Check input and permissions, then retry.',
            ),
      );
    } finally {
      setBusy(false);
    }
  };

  const remove = async (key: AccessKey) => {
    if (
      !(await confirmAction(
        tr(
          `删除“${key.name}”？新的 AK/SK 交换会立即停止；已经签发的机器 JWT 会在 15 分钟内过期。`,
          `Delete “${key.name}”? New AK/SK exchanges stop immediately; already-issued machine JWTs expire within 15 minutes.`,
        ),
      ))
    )
      return;
    setBusy(true);
    try {
      await deleteAccessKey(key.public_id);
      if (page > 0 && data?.items.length === 1) setPage(page - 1);
      else await load();
    } catch {
      setError(tr('删除失败，请重试。', 'Could not delete access key. Try again.'));
    } finally {
      setBusy(false);
    }
  };

  const date = (value: string) => new Date(value).toLocaleString();
  const expiryOptions = [
    { value: 'never', label: tr('永久', 'Never') },
    { value: '30', label: tr('30 天', '30 days') },
    { value: '90', label: tr('90 天', '90 days') },
    { value: '365', label: tr('365 天', '365 days') },
    { value: 'custom', label: tr('自定义', 'Custom') },
  ];

  return (
    <div className="min-w-0 space-y-5 text-xs text-text">
      {dialog}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <h2 className="text-sm font-semibold">{tr('访问密钥', 'Access keys')}</h2>
          <p className="text-text-muted">
            {tr(
              '管理通过 AK/SK 访问 Nexus Hilbert API 的机器凭证；scope 决定可以调用哪些接口。',
              'Manage machine credentials that access the Nexus Hilbert API with AK/SK; scopes decide which endpoints they may call.',
            )}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" onClick={() => void load()} disabled={loading}>
            <RefreshCw size={13} />
            {tr('刷新', 'Refresh')}
          </Button>
          <Button
            size="sm"
            variant="primary"
            onClick={startCreate}
            disabled={!data || busy}
          >
            <Plus size={13} />
            {tr('创建访问密钥', 'Create access key')}
          </Button>
        </div>
      </div>

      {error && <div role="alert" className="text-red-500">{error}</div>}
      {notice && !created && (
        <p role="status" className="break-words text-text-muted">{notice}</p>
      )}

      {loading && !data ? (
        <p role="status">{tr('加载中…', 'Loading…')}</p>
      ) : data?.items.length === 0 && !error ? (
        <EmptyStateCard
          icon={KeyRound}
          title={tr('还没有访问密钥', 'No access keys yet')}
          hint={tr(
            '创建一个 AK/SK，供同步服务或自动化任务访问 API。',
            'Create an AK/SK for sync services or automation to call the API.',
          )}
          action={
            <Button variant="primary" onClick={startCreate} disabled={!data || busy}>
              {tr('创建访问密钥', 'Create access key')}
            </Button>
          }
        />
      ) : data ? (
        <Card className="divide-y divide-border">
          {data.items.map((key) => {
            const expired = key.expires_at !== null && Date.parse(key.expires_at) <= Date.now();
            return (
              <div
                key={key.public_id}
                className="flex flex-wrap items-start justify-between gap-3 p-4"
              >
                <div className="min-w-0 flex-1 basis-64 space-y-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="break-all font-medium">{key.name}</span>
                    <Chip tone={expired ? 'default' : 'success'}>
                      {expired ? tr('已过期', 'Expired') : tr('有效', 'Active')}
                    </Chip>
                  </div>
                  <div className="flex min-w-0 items-center gap-2">
                    <code className="min-w-0 break-all font-mono text-text-muted">
                      ak_{key.public_id}
                    </code>
                    <Button
                      size="icon"
                      aria-label={tr('复制 AK', 'Copy AK')}
                      onClick={() => void copy(`ak_${key.public_id}`)}
                    >
                      <Copy size={14} />
                    </Button>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {key.scopes.slice(0, 4).map((scope) => (
                      <Chip key={scope} dense className="font-mono">{scope}</Chip>
                    ))}
                    {key.scopes.length > 4 && <Chip dense>+{key.scopes.length - 4}</Chip>}
                    {key.scopes.length === 0 && (
                      <span className="text-text-muted">{tr('未授予 scope', 'No scopes')}</span>
                    )}
                  </div>
                  <p className="text-text-muted">
                    {tr('创建：', 'Created: ')}
                    {date(key.created_at)}
                  </p>
                  <p className="text-text-muted">
                    {tr('到期：', 'Expires: ')}
                    {key.expires_at ? date(key.expires_at) : tr('永久', 'Never')} ·{' '}
                    {tr('最近使用：', 'Last used: ')}
                    {key.last_used_at ? date(key.last_used_at) : tr('从未', 'Never used')}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <Button size="sm" disabled={busy} onClick={() => startEdit(key)}>
                    {tr('编辑', 'Edit')}
                  </Button>
                  <Button
                    variant="dangerGhost"
                    size="sm"
                    disabled={busy}
                    onClick={() => void remove(key)}
                  >
                    {tr('删除', 'Delete')}
                  </Button>
                </div>
              </div>
            );
          })}
        </Card>
      ) : null}

      {data && (
        <PaginationFooter
          page={page}
          pageSize={20}
          shown={data.items.length}
          total={data.total}
          loading={loading || busy}
          onPageChange={setPage}
        />
      )}

      <Modal
        open={formOpen}
        onClose={closeForm}
        title={editing ? tr('编辑访问密钥', 'Edit access key') : tr('创建访问密钥', 'Create access key')}
        size="lg"
        footer={
          <>
            <Button disabled={busy} onClick={closeForm}>
              {tr('取消', 'Cancel')}
            </Button>
            <Button
              variant="primary"
              type="submit"
              form={editing ? 'edit-access-key' : 'create-access-key'}
              disabled={busy || !name.trim() || scopes.length === 0}
            >
              {editing
                ? busy
                  ? tr('保存中…', 'Saving…')
                  : tr('保存', 'Save')
                : busy
                  ? tr('创建中…', 'Creating…')
                  : tr('创建', 'Create')}
            </Button>
          </>
        }
      >
        <form
          id={editing ? 'edit-access-key' : 'create-access-key'}
          onSubmit={(event) => void save(event)}
          className="space-y-4"
        >
          {formError && <p role="alert" className="text-xs text-red-500">{formError}</p>}
          <div className="space-y-1">
            <Label htmlFor="access-key-name">{tr('名称', 'Name')}</Label>
            <Input
              id="access-key-name"
              required
              maxLength={128}
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={tr('例如：Consul 同步', 'For example: Consul sync')}
              autoComplete="off"
            />
          </div>
          <div className="space-y-1">
            <Label>{tr('有效期', 'Expiry')}</Label>
            <Select
              className="w-full"
              label={tr('有效期', 'Expiry')}
              value={expiry}
              onValueChange={setExpiry}
              options={expiryOptions}
            />
          </div>
          {expiry === 'custom' && (
            <div className="space-y-1">
              <Label htmlFor="access-key-expiry">
                {tr('到期时间（本地时区）', 'Expiry time (local timezone)')}
              </Label>
              <Input
                id="access-key-expiry"
                type="datetime-local"
                required
                value={customExpiry}
                onChange={(event) => setCustomExpiry(event.target.value)}
              />
            </div>
          )}
          {expiry === 'never' && (
            <p className="text-xs text-text-muted">
              {tr(
                '永久有效的密钥不会因时间失效；仍可随时删除，账号禁用或降权也会使其失效。',
                'A permanent key has no time expiry. It can still be deleted at any time, and account suspension or loss of admin access disables it.',
              )}
            </p>
          )}
          <fieldset className="space-y-3">
            <legend className="mb-2 text-xs font-medium">
              {tr('可访问的 scope', 'Allowed scopes')}
            </legend>
            <label className="flex w-fit cursor-pointer items-center gap-2 text-xs">
              <Checkbox
                aria-label={tr('全选', 'Select all')}
                checked={allSelected}
                indeterminate={!allSelected && scopes.some((scope) => availableScopes.includes(scope))}
                disabled={busy || availableScopes.length === 0}
                onCheckedChange={() => setScopes(allSelected ? [] : availableScopes)}
              />
              {tr('全选', 'Select all')}
            </label>
            {groups.map(([resource, groupScopes]) => {
              const [resourceZh, resourceEn] = resourceLabel(resource);
              return (
                <div
                  key={resource}
                  className="grid gap-2 border-b border-border pb-3 last:border-0 sm:grid-cols-[150px_1fr]"
                >
                  <span className="text-xs text-text-muted">{tr(resourceZh, resourceEn)}</span>
                  <div className="flex flex-wrap gap-x-4 gap-y-2">
                    {groupScopes.map((scope) => {
                      const [actionZh, actionEn] = actionLabel(scope.split(':')[1] ?? scope);
                      return (
                        <label key={scope} className="flex items-center gap-2 text-xs">
                          <Checkbox
                            checked={scopes.includes(scope)}
                            onCheckedChange={(checked) => toggle(scope, checked)}
                            aria-label={tr(
                              `${resourceZh}：${actionZh}`,
                              `${resourceEn}: ${actionEn}`,
                            )}
                          />
                          {tr(actionZh, actionEn)}
                        </label>
                      );
                    })}
                  </div>
                </div>
              );
            })}
          </fieldset>
          {editing && (
            <p className="text-xs text-text-muted">
              {tr(
                '保存不会更换密钥（SK）；如需更换密钥，请删除后重新创建。',
                'Saving does not rotate the secret key (SK); delete and recreate the key to rotate it.',
              )}
            </p>
          )}
          <p className="text-xs text-text-muted">
            {tr(
              '访问密钥只在创建后显示一次。scope 以服务端固定的机器可调用目录为准。',
              'The access key is shown only once after creation. Scopes come from the server’s fixed machine-callable catalog.',
            )}
          </p>
        </form>
      </Modal>

      <Modal
        open={!!created}
        onClose={() => {
          setCreated(null);
          setNotice('');
        }}
        title={tr('保存你的访问密钥', 'Save your access key')}
        size="lg"
        footer={
          <Button
            variant="primary"
            onClick={() => {
              setCreated(null);
              setNotice('');
            }}
          >
            {tr('已保存，关闭', 'Saved, close')}
          </Button>
        }
      >
        {created && (
          <div className="space-y-3 text-xs">
            <p>
              {tr(
                'Secret key 只显示这一次。关闭后无法再次查看；如丢失，请删除后重新创建。',
                'The secret key is shown only once. It cannot be viewed after closing; delete and recreate the key if it is lost.',
              )}
            </p>
            <div className="space-y-1">
              <Label htmlFor="created-access-key">{tr('访问密钥（AK）', 'Access key (AK)')}</Label>
              <div className="flex min-w-0 gap-2">
                <Input
                  id="created-access-key"
                  readOnly
                  value={created.access_key}
                  className="min-w-0 flex-1 font-mono"
                  autoComplete="off"
                />
                <Button
                  size="icon"
                  aria-label={tr('复制 AK', 'Copy AK')}
                  onClick={() => void copy(created.access_key)}
                >
                  <Copy size={14} />
                </Button>
              </div>
            </div>
            <div className="space-y-1">
              <Label htmlFor="created-secret-key">{tr('密钥（SK）', 'Secret key (SK)')}</Label>
              <div className="flex min-w-0 gap-2">
                <Input
                  id="created-secret-key"
                  readOnly
                  value={created.secret_key}
                  className="min-w-0 flex-1 font-mono"
                  autoComplete="off"
                />
                <Button
                  size="icon"
                  aria-label={tr('复制 SK', 'Copy SK')}
                  onClick={() => void copy(created.secret_key)}
                >
                  <Copy size={14} />
                </Button>
              </div>
            </div>
            {notice && <p role="status" className="break-words text-text-muted">{notice}</p>}
          </div>
        )}
      </Modal>
    </div>
  );
}
