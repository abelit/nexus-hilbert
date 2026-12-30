import { getAlertStats, listExternalAlerts, listMyAlerts } from '@/api/federation';
import { useI18n } from '@/i18n/locale';
import { severityOptions } from '@/lib/alertSeverity';
import {
  FederatedListPanel,
  type FederatedApi,
  type FederatedField,
} from '@/pages/federation/FederatedListPanel';

const ALERT_BUILTIN = {
  severity: { path: 'alert.labels.severity', zh: '级别', en: 'Severity' },
  status: { path: 'status', zh: '状态', en: 'Status' },
  alertname: { path: 'alertname', zh: '告警', en: 'Alert' },
  summary: { path: 'annotations.summary', zh: '摘要', en: 'Summary' },
  host: { path: 'alert.labels.host', zh: '主机', en: 'Host' },
  created: { path: 'created_at', zh: '触发', en: 'Fired' },
};

const ALERT_FIELDS: FederatedField[] = [
  { key: 'severity', ...ALERT_BUILTIN.severity, render: 'badge' },
  { key: 'status', ...ALERT_BUILTIN.status, render: 'badge' },
  { key: 'alertname', ...ALERT_BUILTIN.alertname, render: 'text' },
  { key: 'summary', ...ALERT_BUILTIN.summary, render: 'text' },
  { key: 'host', ...ALERT_BUILTIN.host, render: 'text' },
  { key: 'created', ...ALERT_BUILTIN.created, render: 'time' },
];

const ALERT_STATUS_OPTIONS = [
  { value: '', label: '全部' },
  { value: 'firing', label: 'Firing' },
  { value: 'resolved', label: 'Resolved' },
];

const ALERT_API: FederatedApi = {
  list: listExternalAlerts,
  mine: listMyAlerts,
  stats: getAlertStats,
};

export function ExternalAlertsPanel() {
  const { tr } = useI18n();
  const alertSeverityOptions = [
    { value: '', label: tr('全部', 'All') },
    ...severityOptions(tr),
  ];
  return (
    <FederatedListPanel
      kind="external_alert"
      titleZh="外部告警"
      titleEn="External alerts"
      subtitleZh="只读 · 数据来自已接入的外部告警源"
      subtitleEn="Read-only · sourced from a configured external alert source"
      nounZh="外部告警"
      nounEn="external alerts"
      defaultFields={ALERT_FIELDS}
      builtinPaths={ALERT_BUILTIN}
      statusOptions={ALERT_STATUS_OPTIONS}
      severityOptions={alertSeverityOptions}
      settingsPath="/settings/federation"
      api={ALERT_API}
    />
  );
}
