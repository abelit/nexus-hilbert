import { useAssistantPage } from '@/lib/assistantPage';
import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock3,
  Copy,
  ExternalLink,
  Link2,
  Loader2,
  RefreshCw,
  ShieldCheck,
  TerminalSquare,
} from 'lucide-react';
import { ApiError } from '@/api/client';
import { checkSystemUpgrade, type UpgradeCommand, type UpgradeInfo } from '@/api/systemUpgrade';
import { deleteSetting, listSettings, setSetting } from '@/api/settings';
import { Button, Card, Input, Label, Textarea } from '@/components/ui';
import { cn } from '@/lib/cn';
import type { IconType } from '@/lib/icon';
import { useI18n } from '@/i18n/locale';

const MIN_MANUAL_REFRESH_MS = 650;

export default function SettingsUpgrade() {
  const { tr, locale } = useI18n();
  const [info, setInfo] = useState<UpgradeInfo | null>(null);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [copied, setCopied] = useState<string | null>(null);

  const run = useCallback(async (manual = false) => {
    setLoading(true);
    setErr(null);
    const started = Date.now();
    try {
      const next = await checkSystemUpgrade();
      setInfo(next);
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      if (manual) {
        const elapsed = Date.now() - started;
        if (elapsed < MIN_MANUAL_REFRESH_MS) {
          await wait(MIN_MANUAL_REFRESH_MS - elapsed);
        }
      }
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void run();
  }, [run]);

  const checkedAt = info?.checked_at
    ? new Date(info.checked_at).toLocaleString(locale === 'zh-CN' ? 'zh-CN' : 'en-US')
    : tr('尚未检测', 'Not checked');
  const publishedAt = info?.published_at
    ? new Date(info.published_at).toLocaleDateString(locale === 'zh-CN' ? 'zh-CN' : 'en-US')
    : null;
  const status = getStatus(info);
  const StatusIcon = status.icon;

  const onCopy = async (command: UpgradeCommand) => {
    await copyText(command.command);
    setCopied(command.id);
    window.setTimeout(() => setCopied((current) => (current === command.id ? null : current)), 1600);
  };

  useAssistantPage('系统升级', 'System upgrade', {
    current_version: info?.current_version,
    latest_version: info?.latest_version,
    update_available: info?.update_available,
    loading,
  });

  return (
    <div className="space-y-4" aria-busy={loading}>
      <Card className="p-4">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <StatusIcon size={15} className={status.iconClass} />
              <h2 className="text-sm font-medium text-zinc-100">{tr('版本升级', 'Version upgrade')}</h2>
              {info && (
                <span className={cn('rounded-full px-2 py-0.5 text-[11px] ring-1', status.badgeClass)}>
                  {tr(status.labelZh, status.labelEn)}
                </span>
              )}
            </div>
            <div className="mt-1 flex items-center gap-1.5 text-[11px] text-zinc-500">
              <Clock3 size={12} className="text-zinc-600" />
              <span>{checkedAt}</span>
            </div>
          </div>
          <Button
            variant="primary"
            onClick={() => void run(true)}
            disabled={loading}
            className="w-full justify-center bg-indigo-600 text-white hover:bg-indigo-500 sm:w-auto"
          >
            {loading ? <Loader2 size={13} className="animate-spin" /> : <RefreshCw size={13} />}
            {loading ? tr('检测中', 'Checking') : tr('检测更新', 'Check updates')}
          </Button>
        </div>
        {err && (
          <div className="mt-3 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
            <div className="flex items-start gap-2">
              <AlertTriangle size={13} className="mt-0.5 shrink-0" />
              <div className="min-w-0">
                <div className="font-medium">{tr('无法获取最新版本', 'Could not check for updates')}</div>
                <div className="mt-1 opacity-80">
                  {tr(
                    '无法从发布源获取版本信息。请检查网络，或在下方配置可访问的发布源。',
                    'Could not read version information from the release source. Check the network, or configure a reachable source below.',
                  )}
                </div>
                <div className="mt-2 break-all font-mono text-[11px] opacity-60">{err}</div>
              </div>
            </div>
          </div>
        )}
      </Card>

      <ReleaseSourceCard onSaved={() => void run()} />

      {loading && !info ? (
        <Card className="flex h-32 items-center justify-center text-sm text-zinc-500">
          <Loader2 size={15} className="mr-2 animate-spin" /> {tr('正在检测最新版本…', 'Checking latest version…')}
        </Card>
      ) : info ? (
        <>
          <VersionSummary info={info} publishedAt={publishedAt} />
          <UpgradeState info={info} />
          <CommandList
            commands={info.commands}
            copied={copied}
            onCopy={(command) => void onCopy(command)}
          />
        </>
      ) : (
        <Card className="p-5 text-sm text-zinc-500">{tr('暂无检测结果', 'No check result yet')}</Card>
      )}
    </div>
  );
}

const UPGRADE_CATEGORY = 'upgrade';
const RELEASE_API_URLS_KEY = 'release_api_urls';
const RELEASE_DOWNLOAD_BASE_KEY = 'download_base';
const MAX_RELEASE_SOURCES = 8;

// ReleaseSourceCard lets an admin point the upgrade check at a reachable
// mirror. Values live in system_settings and override the deployment env, so
// a GitHub-blocked network can use an internal artifact host without a
// restart.
function ReleaseSourceCard({ onSaved }: { onSaved: () => void }) {
  const { tr } = useI18n();
  const [urlsText, setUrlsText] = useState('');
  const [downloadBase, setDownloadBase] = useState('');
  const [hasRow, setHasRow] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState('');

  useEffect(() => {
    let cancelled = false;
    listSettings(UPGRADE_CATEGORY)
      .then((response) => {
        if (cancelled) return;
        const valueOf = (key: string) => response.items.find((item) => item.key === key)?.value ?? '';
        setUrlsText(valueOf(RELEASE_API_URLS_KEY));
        setDownloadBase(valueOf(RELEASE_DOWNLOAD_BASE_KEY));
        setHasRow(
          response.items.some(
            (item) => item.key === RELEASE_API_URLS_KEY || item.key === RELEASE_DOWNLOAD_BASE_KEY,
          ),
        );
        setError(null);
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const onSave = useCallback(async () => {
    const parsed = parseReleaseSources(urlsText, tr);
    if (parsed.error) {
      setError(parsed.error);
      setNotice('');
      return;
    }
    const base = downloadBase.trim();
    const baseError = base === '' ? null : validateReleaseUrl(base, false, tr);
    if (baseError) {
      setError(baseError);
      setNotice('');
      return;
    }
    setSaving(true);
    setError(null);
    setNotice('');
    try {
      const value = parsed.urls.join('\n');
      await setSetting(UPGRADE_CATEGORY, RELEASE_API_URLS_KEY, value, false);
      await setSetting(UPGRADE_CATEGORY, RELEASE_DOWNLOAD_BASE_KEY, base, false);
      setUrlsText(value);
      setHasRow(true);
      setNotice(tr('已保存', 'Saved'));
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }, [downloadBase, onSaved, tr, urlsText]);

  const onReset = useCallback(async () => {
    setSaving(true);
    setError(null);
    setNotice('');
    try {
      await deleteSetting(UPGRADE_CATEGORY, RELEASE_API_URLS_KEY);
      await deleteSetting(UPGRADE_CATEGORY, RELEASE_DOWNLOAD_BASE_KEY);
      setUrlsText('');
      setDownloadBase('');
      setHasRow(false);
      setNotice(tr('已恢复默认源', 'Restored default source'));
      onSaved();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }, [onSaved, tr]);

  return (
    <Card className="p-4">
      <div className="flex items-center gap-2">
        <Link2 size={14} className="text-zinc-400" />
        <h2 className="text-sm font-medium text-zinc-100">{tr('发布源', 'Release source')}</h2>
      </div>
      <p className="mt-1 text-xs leading-relaxed text-zinc-500">
        {tr(
          '升级检测按顺序请求这些地址，第一个成功的结果生效。留空则使用环境变量或默认的 GitHub 发布源。',
          'Upgrade checks request these sources in order and use the first success. Empty values fall back to the environment or the default GitHub source.',
        )}
      </p>

      {loading ? (
        <div className="mt-4 flex h-10 items-center text-xs text-zinc-500">
          <Loader2 size={13} className="mr-2 animate-spin" /> {tr('加载中…', 'Loading…')}
        </div>
      ) : (
        <>
          <div className="mt-4">
            <Label htmlFor="release-api-urls">{tr('版本元数据地址', 'Release metadata URLs')}</Label>
            <Textarea
              id="release-api-urls"
              rows={3}
              spellCheck={false}
              placeholder="https://mirror.example.com/nexus-hilbert/latest.json"
              value={urlsText}
              onChange={(event) => {
                setUrlsText(event.target.value);
                setNotice('');
              }}
            />
            <p className="mt-1 text-[11px] leading-relaxed text-zinc-600">
              {tr(
                `每行一个 http(s) 地址，最多 ${MAX_RELEASE_SOURCES} 个。`,
                `One http(s) URL per line, up to ${MAX_RELEASE_SOURCES}.`,
              )}
            </p>
          </div>

          <div className="mt-4">
            <Label htmlFor="release-download-base">{tr('下载基址', 'Download base')}</Label>
            <Input
              id="release-download-base"
              spellCheck={false}
              placeholder="https://mirror.example.com/nexus-hilbert/releases/download"
              value={downloadBase}
              onChange={(event) => {
                setDownloadBase(event.target.value);
                setNotice('');
              }}
            />
            <p className="mt-1 text-[11px] leading-relaxed text-zinc-600">
              {tr(
                '用于拼接升级命令中的安装包地址；留空使用默认 GitHub Releases。',
                'Used to build package URLs in the upgrade commands; empty uses GitHub Releases.',
              )}
            </p>
          </div>

          <p className="mt-2 text-[11px] leading-relaxed text-zinc-500">
            {hasRow
              ? tr('当前由界面配置，优先于部署环境变量。', 'Configured here; overrides the deployment environment.')
              : tr('尚未保存，使用环境变量或默认源。', 'Not saved yet; using the environment or default source.')}
          </p>

          {error && <div className="mt-3 text-xs text-red-400">{error}</div>}

          <div className="mt-4 flex flex-wrap items-center gap-3">
            <Button type="button" variant="primary" disabled={saving} onClick={() => void onSave()}>
              {saving ? <Loader2 size={13} className="mr-1.5 animate-spin" /> : null}
              {tr('保存发布源', 'Save release source')}
            </Button>
            <Button type="button" variant="ghost" disabled={saving || !hasRow} onClick={() => void onReset()}>
              {tr('恢复默认源', 'Restore default source')}
            </Button>
            {notice && <span className="text-xs text-emerald-400">{notice}</span>}
          </div>
        </>
      )}
    </Card>
  );
}

function parseReleaseSources(
  raw: string,
  tr: (zh: string, en: string) => string,
): { urls: string[]; error: string | null } {
  const urls = [...new Set(raw.split(/[,\s;]+/).map((value) => value.trim()).filter(Boolean))];
  if (urls.length > MAX_RELEASE_SOURCES) {
    return {
      urls,
      error: tr(`最多 ${MAX_RELEASE_SOURCES} 个地址`, `At most ${MAX_RELEASE_SOURCES} URLs`),
    };
  }
  for (const url of urls) {
    const error = validateReleaseUrl(url, true, tr);
    if (error) return { urls, error };
  }
  return { urls, error: null };
}

function validateReleaseUrl(
  raw: string,
  requirePath: boolean,
  tr: (zh: string, en: string) => string,
): string | null {
  if (raw.length > 512) {
    return tr('地址不能超过 512 个字符', 'URLs must be at most 512 characters');
  }
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    return tr(
      '必须是完整的 http(s) 地址，例如 https://mirror.example.com/latest.json',
      'Must be a full http(s) URL, e.g. https://mirror.example.com/latest.json',
    );
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return tr('地址必须使用 http 或 https', 'The URL must use http or https');
  }
  if (parsed.username || parsed.password || parsed.search || parsed.hash) {
    return tr('地址不能包含账号、查询参数或片段', 'The URL must not contain credentials, query, or fragment');
  }
  if (requirePath && (parsed.pathname === '' || parsed.pathname === '/')) {
    return tr('版本元数据地址必须包含路径', 'The release metadata URL must include a path');
  }
  return null;
}

function VersionSummary({ info, publishedAt }: { info: UpgradeInfo; publishedAt: string | null }) {
  const { tr } = useI18n();
  return (
    <div className="grid gap-2 sm:grid-cols-2">
      <Card compact>
        <div className="text-xs text-zinc-500">{tr('当前版本', 'Current version')}</div>
        <div className="mt-1 font-mono text-lg font-semibold text-zinc-100">
          {info.current_version || tr('开发构建', 'Development build')}
        </div>
      </Card>
      <Card compact>
        <div className="flex items-center justify-between gap-2">
          <div className="text-xs text-zinc-500">{tr('最新版本', 'Latest version')}</div>
          {info.release_url && (
            <a
              href={info.release_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-xs text-accent hover:text-accent/80"
            >
              {tr('Release', 'Release')}
              <ExternalLink size={11} />
            </a>
          )}
        </div>
        <div className="mt-1 font-mono text-lg font-semibold text-zinc-100">{info.latest_version}</div>
        {publishedAt && <div className="mt-1 text-[11px] text-zinc-500">{publishedAt}</div>}
      </Card>
    </div>
  );
}

function UpgradeState({ info }: { info: UpgradeInfo }) {
  const { tr } = useI18n();
  if (!info.comparison_supported) {
    return (
      <StatePanel
        tone="warning"
        icon={AlertTriangle}
        title={tr('当前构建版本无法比较', 'Current build cannot be compared')}
        text={tr('开发构建或非标准版本号不会自动判断是否需要升级。', 'Development or non-standard versions cannot be compared automatically.')}
      />
    );
  }
  if (info.update_available) {
    return (
      <StatePanel
        tone="info"
        icon={TerminalSquare}
        title={tr('发现新版本', 'New version available')}
        text={tr('复制下面的升级命令，在目标服务器终端执行。', 'Copy an upgrade command below and run it on the target server terminal.')}
      />
    );
  }
  return (
    <StatePanel
      tone="success"
      icon={CheckCircle2}
      title={tr('当前已是最新版本', 'Already up to date')}
      text={tr('仍可复制命令用于重新安装当前版本。', 'You can still copy a command to reinstall the current version.')}
    />
  );
}

function StatePanel({
  tone,
  icon: Icon,
  title,
  text,
}: {
  tone: 'success' | 'warning' | 'info';
  icon: IconType;
  title: string;
  text: string;
}) {
  const toneClass = {
    success: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-200',
    warning: 'border-amber-500/25 bg-amber-500/10 text-amber-200',
    info: 'border-sky-500/30 bg-sky-500/10 text-sky-300',
  }[tone];
  return (
    <div className={cn('rounded-xl border px-4 py-3', toneClass)}>
      <div className="flex items-start gap-2">
        <Icon size={15} className="mt-0.5 shrink-0" />
        <div className="min-w-0">
          <div className="text-sm font-medium">{title}</div>
          <div className="mt-1 text-xs opacity-80">{text}</div>
        </div>
      </div>
    </div>
  );
}

function CommandList({
  commands,
  copied,
  onCopy,
}: {
  commands: UpgradeCommand[];
  copied: string | null;
  onCopy: (command: UpgradeCommand) => void;
}) {
  const { tr } = useI18n();
  const ordered = useMemo(() => {
    const auto = commands.find((item) => item.id === 'auto');
    const rest = commands.filter((item) => item.id !== 'auto');
    return auto ? [...rest, auto] : commands;
  }, [commands]);
  return (
    <section className="space-y-2">
      <div className="flex items-center gap-2 px-1 text-xs font-medium text-zinc-400">
        <TerminalSquare size={13} />
        <span>{tr('升级命令', 'Upgrade commands')}</span>
      </div>
      <Card compact className="divide-y divide-zinc-800/60 p-0">
        {ordered.map((item) => (
          <div key={item.id}>
            <div className="flex flex-col gap-2 p-3 sm:flex-row sm:items-center sm:justify-between">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="text-sm font-medium text-zinc-100">{commandLabel(item, tr)}</span>
                </div>
                <div className="mt-1 font-mono text-[11px] text-zinc-500">{item.arch}</div>
              </div>
              <Button
                variant="ghost"
                onClick={() => onCopy(item)}
                className="w-full justify-center sm:w-auto"
              >
                <Copy size={12} />
                {copied === item.id ? tr('已复制', 'Copied') : tr('复制命令', 'Copy command')}
              </Button>
            </div>
            <pre className="whitespace-pre-wrap break-words border-t border-zinc-200 bg-zinc-50 px-3 py-2 text-[12px] leading-6 text-zinc-800 dark:border-zinc-800/60 dark:bg-zinc-950/60 dark:text-zinc-200">
              <code>{item.command}</code>
            </pre>
          </div>
        ))}
      </Card>
    </section>
  );
}

function getStatus(info: UpgradeInfo | null) {
  if (!info) {
    return {
      icon: ShieldCheck,
      iconClass: 'text-zinc-500',
      labelZh: '未检测',
      labelEn: 'Not checked',
      badgeClass: 'bg-zinc-500/10 text-zinc-300 ring-zinc-500/25',
    };
  }
  if (!info.comparison_supported) {
    return {
      icon: AlertTriangle,
      iconClass: 'text-amber-500',
      labelZh: '需人工确认',
      labelEn: 'Manual check',
      badgeClass: 'bg-amber-500/10 text-amber-300 ring-amber-500/25',
    };
  }
  if (info.update_available) {
    return {
      icon: TerminalSquare,
      iconClass: 'text-sky-500',
      labelZh: '可升级',
      labelEn: 'Update available',
      badgeClass: 'bg-sky-500/10 text-sky-300 ring-sky-500/25',
    };
  }
  return {
    icon: CheckCircle2,
    iconClass: 'text-emerald-500',
    labelZh: '最新',
    labelEn: 'Up to date',
    badgeClass: 'bg-emerald-500/10 text-emerald-300 ring-emerald-500/25',
  };
}

function commandLabel(item: UpgradeCommand, tr: (zh: string, en: string) => string) {
  switch (item.id) {
    case 'auto':
      return tr('自动识别 Linux 架构', 'Auto-detect Linux arch');
    case 'linux-amd64':
      return tr('Linux amd64 服务器', 'Linux amd64 server');
    case 'linux-arm64':
      return tr('Linux arm64 服务器', 'Linux arm64 server');
    default:
      return item.label;
  }
}

async function copyText(text: string) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const el = document.createElement('textarea');
  el.value = text;
  el.setAttribute('readonly', 'true');
  el.style.position = 'fixed';
  el.style.opacity = '0';
  document.body.appendChild(el);
  el.select();
  document.execCommand('copy');
  document.body.removeChild(el);
}

function wait(ms: number) {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}
