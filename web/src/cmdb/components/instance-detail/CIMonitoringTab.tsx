import { useCallback, useEffect, useState } from 'react';
import { Bell, ExternalLink, Loader2, MonitorPlay, RefreshCw } from 'lucide-react';

import { Button, Chip, EmptyState } from '@/components/ui';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/Tabs';
import { useI18n } from '@/i18n/locale';
import { useThemeMode, type ResolvedTheme } from '@/store/mode';
import { ApiError } from '@/api/client';
import { fetchGrafanaRootURL, openObservabilityUrl } from '@/lib/drilldown';
import {
  getCIGrafana,
  getCIPromAlerts,
  type GrafanaCI,
  type PromCI,
} from '@/api/ciMonitoring';

function buildDashboardURL(base: string, grafana: GrafanaCI, theme: ResolvedTheme): string {
  const params = new URLSearchParams();
  params.set('from', 'now-6h');
  params.set('to', 'now');
  for (const [key, value] of Object.entries(grafana.vars ?? {})) {
    if (value) params.set(`var-${key}`, value);
  }
  // Native Grafana query parameters (theme, kiosk, refresh, ...) are passed
  // through verbatim; an explicit link-level theme wins over the UI theme.
  for (const [key, value] of Object.entries(grafana.params ?? {})) {
    if (value) params.set(key, value);
  }
  if (!params.has('theme')) params.set('theme', theme);
  const slug = grafana.slug?.trim() || 'detail';
  return `${base.replace(/\/+$/, '')}/d/${grafana.uid}/${slug}?${params.toString()}`;
}

export function CIMonitoringTab({ ciID }: { ciID: number }) {
  const { tr } = useI18n();
  const { resolved: theme } = useThemeMode();
  const [grafana, setGrafana] = useState<GrafanaCI | null>(null);
  const [prom, setProm] = useState<PromCI | null>(null);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState<string | null>(null);
  const [opening, setOpening] = useState(false);
  const [embedURL, setEmbedURL] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    // One provider failing must not hide the other: Prometheus can be down
    // while the Grafana deep link is still useful.
    const [gResult, pResult] = await Promise.allSettled([
      getCIGrafana(ciID),
      getCIPromAlerts(ciID),
    ]);
    const g = gResult.status === 'fulfilled' ? gResult.value : null;
    const p = pResult.status === 'fulfilled' ? pResult.value : null;
    setGrafana(g);
    setProm(p);
    if (!g && !p) {
      const reason = gResult.status === 'rejected' ? gResult.reason : pResult.status === 'rejected' ? pResult.reason : null;
      setErr(reason instanceof ApiError ? reason.message : (reason as Error)?.message || 'Could not load monitoring');
    } else {
      setErr(null);
    }
    setLoading(false);
  }, [ciID]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!grafana?.configured || !grafana.uid || grafana.open_mode !== 'embed') {
      setEmbedURL(null);
      return;
    }
    let alive = true;
    setEmbedURL(null);
    void (async () => {
      const base = grafana.root_url?.trim() || await fetchGrafanaRootURL();
      if (alive) setEmbedURL(buildDashboardURL(base, grafana, theme));
    })().catch(() => {
      if (alive) setEmbedURL(null);
    });
    return () => {
      alive = false;
    };
  }, [grafana, theme]);

  async function openDashboard() {
    if (!grafana?.configured || !grafana.uid) return;
    setOpening(true);
    try {
      const base = grafana.root_url?.trim() || await fetchGrafanaRootURL();
      await openObservabilityUrl(buildDashboardURL(base, grafana, theme));
    } finally {
      setOpening(false);
    }
  }

  if (loading) {
    return <p className="py-6 text-center text-xs text-text-faint">{tr('加载中…', 'Loading…')}</p>;
  }
  if (err) {
    return (
      <div className="rounded-lg border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-600 dark:text-red-300">
        <div>{tr('加载监控信息失败：', 'Could not load monitoring: ')}{err}</div>
        <Button variant="subtle" size="sm" type="button" className="mt-2" onClick={() => void load()}>
          {tr('重试', 'Retry')}
        </Button>
      </div>
    );
  }

  const hasGrafana = Boolean(grafana?.configured);
  const hasProm = Boolean(prom?.configured);
  const embedGrafana = hasGrafana && Boolean(grafana?.uid) && grafana?.open_mode === 'embed';
  const connectionDisabled = grafana?.reason === 'connection_disabled' || prom?.reason === 'connection_disabled';
  const noMatchingRule = grafana?.reason === 'no_matching_link' || prom?.reason === 'no_matching_link';
  if (!hasGrafana && !hasProm) {
    return (
      <EmptyState
        icon={MonitorPlay}
        title={connectionDisabled
          ? tr('监控连接已停用', 'Monitoring connection disabled')
          : noMatchingRule
            ? tr('当前实例未匹配监控规则', 'No monitoring rule matches this instance')
            : tr('该模型未配置监控链接', 'No monitoring link for this model')}
        hint={connectionDisabled
          ? tr('管理员可在 设置 → CI 监控 中启用平台连接，或检查外部连接。', 'An admin can enable the platform connection in Settings → CI monitoring, or check the external connection.')
          : noMatchingRule
            ? tr('管理员可在 设置 → CI 监控 中检查匹配条件、优先级或默认链接。', 'An admin can check the match conditions, priority, or default link in Settings → CI monitoring.')
            : tr('管理员可在设置 → CI 监控中绑定 Grafana 仪表盘或 Prometheus 标签。', 'An admin can bind a Grafana dashboard or Prometheus labels in Settings → CI monitoring.')}
      />
    );
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between text-[11px] text-text-faint">
        <span>{tr('只读 · 使用 CI 监控中配置的 Grafana / Prometheus 连接', 'Read-only · uses the Grafana / Prometheus connections configured in CI monitoring')}</span>
        <Button variant="subtle" size="sm" type="button" onClick={() => void load()}>
          <RefreshCw size={12} /> {tr('刷新', 'Refresh')}
        </Button>
      </div>

      {hasGrafana && hasProm ? (
        <Tabs defaultValue="grafana" className="space-y-3">
          <TabsList>
            <TabsTrigger value="grafana">
              <MonitorPlay size={13} aria-hidden="true" />
              {tr('Grafana 仪表盘', 'Grafana dashboard')}
            </TabsTrigger>
            <TabsTrigger value="prometheus">
              <Bell size={13} aria-hidden="true" />
              {tr('Prometheus 告警', 'Prometheus alerts')}
              {(prom?.total ?? 0) > 0 && (
                <span className="rounded-full bg-red-500/15 px-1.5 py-0.5 text-[10px] font-medium text-red-600 dark:text-red-300">
                  {prom?.total}
                </span>
              )}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="grafana" className="space-y-3">
        <div className="overflow-hidden rounded-lg border border-border">
          <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
            <div className="min-w-0">
              <div className="text-xs font-medium text-text">{tr('Grafana 仪表盘', 'Grafana dashboard')}</div>
              <div className="mt-0.5 truncate font-mono text-[11px] text-text-muted">
                {grafana?.uid}
                {grafana?.slug ? ` / ${grafana.slug}` : ''}
              </div>
            </div>
            <Button
              variant={embedGrafana ? 'outline' : 'primary'}
              size="sm"
              type="button"
              onClick={() => void openDashboard()}
              disabled={opening}
            >
              <ExternalLink size={12} />{' '}
              {opening
                ? tr('打开中…', 'Opening…')
                : embedGrafana
                  ? tr('新窗口打开', 'Open in new tab')
                  : tr('打开监控看板', 'Open dashboard')}
            </Button>
          </div>
          {embedGrafana && (
            <div className="relative h-[68vh] min-h-[360px] border-t border-border bg-card">
              {embedURL ? (
                <iframe
                  src={embedURL}
                  title={tr('Grafana 仪表盘', 'Grafana dashboard')}
                  className="h-full w-full border-0"
                  allowFullScreen
                />
              ) : (
                <div className="flex h-full items-center justify-center gap-2 text-xs text-text-muted">
                  <Loader2 size={14} className="animate-spin" aria-hidden="true" />
                  {tr('仪表盘加载中…', 'Loading dashboard…')}
                </div>
              )}
            </div>
          )}
        </div>
          </TabsContent>
          <TabsContent value="prometheus" className="space-y-3">
        <div className="rounded-lg border border-border">
          <div className="flex items-center justify-between px-3 py-2 text-xs">
            <span className="font-medium text-text">{tr('Prometheus 活动告警', 'Prometheus active alerts')}</span>
            <span className="text-text-faint">{tr(`共 ${prom?.total ?? 0} 条`, `${prom?.total ?? 0} alert(s)`)}</span>
          </div>
          {prom?.alerts.length === 0 ? (
            <p className="px-3 pb-3 text-[11px] text-text-faint">
              {prom?.reason === 'no_ci_value'
                ? tr('该 CI 没有可匹配的标签值。', 'This CI has no value for the mapped labels.')
                : tr('当前没有匹配的活动告警。', 'No active alerts match right now.')}
            </p>
          ) : (
            <ul className="divide-y divide-border border-t border-border">
              {prom?.alerts.map((alert, index) => {
                const name = alert.labels.alertname || tr('未命名告警', 'Unnamed alert');
                const severity = alert.labels.severity || '';
                return (
                  <li key={`${name}-${index}`} className="flex items-start justify-between gap-3 px-3 py-2">
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-text">{name}</div>
                      <div className="mt-0.5 truncate font-mono text-[11px] text-text-muted">
                        {Object.entries(alert.labels)
                          .filter(([key]) => key !== '__name__' && key !== 'alertname')
                          .map(([key, value]) => `${key}=${value}`)
                          .join(' ')}
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {severity && <Chip tone={severity === 'critical' ? 'danger' : severity === 'warning' ? 'warning' : 'info'}>{severity}</Chip>}
                      <Chip tone={alert.state === 'firing' ? 'danger' : 'success'}>{alert.state}</Chip>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
          </TabsContent>
        </Tabs>
      ) : (
        <>
      {hasGrafana && (
        <div className="overflow-hidden rounded-lg border border-border">
          <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
            <div className="min-w-0">
              <div className="text-xs font-medium text-text">{tr('Grafana 仪表盘', 'Grafana dashboard')}</div>
              <div className="mt-0.5 truncate font-mono text-[11px] text-text-muted">
                {grafana?.uid}
                {grafana?.slug ? ` / ${grafana.slug}` : ''}
              </div>
            </div>
            <Button
              variant={embedGrafana ? 'outline' : 'primary'}
              size="sm"
              type="button"
              onClick={() => void openDashboard()}
              disabled={opening}
            >
              <ExternalLink size={12} />{' '}
              {opening
                ? tr('打开中…', 'Opening…')
                : embedGrafana
                  ? tr('新窗口打开', 'Open in new tab')
                  : tr('打开监控看板', 'Open dashboard')}
            </Button>
          </div>
          {embedGrafana && (
            <div className="relative h-[68vh] min-h-[360px] border-t border-border bg-card">
              {embedURL ? (
                <iframe
                  src={embedURL}
                  title={tr('Grafana 仪表盘', 'Grafana dashboard')}
                  className="h-full w-full border-0"
                  allowFullScreen
                />
              ) : (
                <div className="flex h-full items-center justify-center gap-2 text-xs text-text-muted">
                  <Loader2 size={14} className="animate-spin" aria-hidden="true" />
                  {tr('仪表盘加载中…', 'Loading dashboard…')}
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {hasProm && (
        <div className="rounded-lg border border-border">
          <div className="flex items-center justify-between px-3 py-2 text-xs">
            <span className="font-medium text-text">{tr('Prometheus 活动告警', 'Prometheus active alerts')}</span>
            <span className="text-text-faint">{tr(`共 ${prom?.total ?? 0} 条`, `${prom?.total ?? 0} alert(s)`)}</span>
          </div>
          {prom?.alerts.length === 0 ? (
            <p className="px-3 pb-3 text-[11px] text-text-faint">
              {prom?.reason === 'no_ci_value'
                ? tr('该 CI 没有可匹配的标签值。', 'This CI has no value for the mapped labels.')
                : tr('当前没有匹配的活动告警。', 'No active alerts match right now.')}
            </p>
          ) : (
            <ul className="divide-y divide-border border-t border-border">
              {prom?.alerts.map((alert, index) => {
                const name = alert.labels.alertname || tr('未命名告警', 'Unnamed alert');
                const severity = alert.labels.severity || '';
                return (
                  <li key={`${name}-${index}`} className="flex items-start justify-between gap-3 px-3 py-2">
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-text">{name}</div>
                      <div className="mt-0.5 truncate font-mono text-[11px] text-text-muted">
                        {Object.entries(alert.labels)
                          .filter(([key]) => key !== '__name__' && key !== 'alertname')
                          .map(([key, value]) => `${key}=${value}`)
                          .join(' ')}
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {severity && <Chip tone={severity === 'critical' ? 'danger' : severity === 'warning' ? 'warning' : 'info'}>{severity}</Chip>}
                      <Chip tone={alert.state === 'firing' ? 'danger' : 'success'}>{alert.state}</Chip>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
        </>
      )}

      {!hasGrafana && grafana?.reason === 'connection_disabled' && (
        <p className="text-[11px] text-text-faint">
          {tr('Grafana 监控连接已停用；请检查 设置 → CI 监控。', 'The Grafana monitoring connection is disabled; check Settings → CI monitoring.')}
        </p>
      )}
      {!hasGrafana && grafana?.reason === 'no_matching_link' && (
        <p className="text-[11px] text-text-faint">
          {tr('当前实例未匹配任何 Grafana 监控规则。', 'No Grafana monitoring rule matches this instance.')}
        </p>
      )}
      {!hasProm && prom?.reason === 'no_matching_link' && (
        <p className="text-[11px] text-text-faint">
          {tr('当前实例未匹配任何 Prometheus 监控规则。', 'No Prometheus monitoring rule matches this instance.')}
        </p>
      )}
      {!hasProm && (prom?.reason === 'prometheus_unavailable' || prom?.reason === 'connection_disabled') && (
        <p className="text-[11px] text-text-faint">
          {prom.reason === 'connection_disabled'
            ? tr('Prometheus 监控连接已停用；请检查 设置 → CI 监控。', 'The Prometheus monitoring connection is disabled; check Settings → CI monitoring.')
            : tr('Prometheus 集成未启用；请检查 Settings → 集成。', 'The Prometheus integration is not enabled; check Settings → Integrations.')}
        </p>
      )}
    </div>
  );
}
