import { request } from './client';

export type CMDBStatusState =
  | 'synced'
  | 'pending'
  | 'syncing'
  | 'conflict'
  | 'rejected'
  | 'failed'
  | 'dry_run'
  | 'never'
  | 'suppressed'
  | 'retired'
  | 'unavailable'
  | string;

export type CMDBStatus = {
  state: CMDBStatusState;
  ci_id?: number;
  reason?: string;
  batch_id?: string;
  request_id?: number;
  last_synced_at?: string;
  observed_at?: string;
  last_seen_at?: string;
};

export type InfraSyncSourceType = 'device' | 'network_device' | 'k8s_cluster' | 'k8s_node' | string;

export type InfraSyncFieldMapping = {
  source: string;
  target: string;
};

export type InfraSyncSourceMapping = {
  source_type: InfraSyncSourceType;
  enabled: boolean;
  target_model: string;
  fields: InfraSyncFieldMapping[];
};

export type InfraSyncSourceFieldSpec = {
  key: string;
  default_target: string;
  value_type: string;
};

export type InfraSyncSourceSpec = {
  key: InfraSyncSourceType;
  default_target_model: string;
  fields: InfraSyncSourceFieldSpec[];
};

export type InfraSyncSourceReadiness = {
  target_model: string;
  ready: boolean;
  unique_attribute?: string;
  errors?: string[];
};

export type InfraSyncSettings = {
  enabled: boolean;
  interval_seconds: number;
  dry_run: boolean;
  sources: InfraSyncSourceMapping[];
  source_catalog: InfraSyncSourceSpec[];
  source_readiness?: Record<string, InfraSyncSourceReadiness>;
  models_ready?: Record<string, boolean>;
  models_ready_error?: string;
  device_model?: string;
  k8s_cluster_model?: string;
  k8s_node_model?: string;
};

export type InfraSyncTargetType = 'device' | 'network_device' | 'k8s_cluster' | 'k8s_node';

export type InfraSyncRequest = {
  id: number;
  target_type: InfraSyncTargetType | string;
  target_id: number;
  source_id: string;
  target_name?: string;
  status: string;
  requested_by?: number;
  requested_by_email?: string;
  requested_at?: string;
  claimed_at?: string;
  claimed_by?: string;
  finished_at?: string;
  message?: string;
  batch_id?: string;
  ci_id?: number;
};

export function getInfraSyncSettings(): Promise<InfraSyncSettings> {
  return request<InfraSyncSettings>('GET', '/infra-sync/settings');
}

export type InfraSyncSettingsInput = {
  enabled: boolean;
  interval_seconds: number;
  dry_run: boolean;
  sources: InfraSyncSourceMapping[];
};

export function updateInfraSyncSettings(input: InfraSyncSettingsInput): Promise<InfraSyncSettings> {
  return request<InfraSyncSettings>('PUT', '/infra-sync/settings', input);
}

export function requestInfraSync(
  targetType: InfraSyncTargetType,
  targetId: number,
): Promise<InfraSyncRequest> {
  return request<InfraSyncRequest>('POST', '/infra-sync/requests', {
    target_type: targetType,
    target_id: targetId,
  });
}
