import { request } from './client';

export type AlertBindingLabelCondition = {
  path: string;
  op: string;
  value?: string | boolean;
  values?: string[];
};

export type AlertBindingMatch = {
  receiver?: string;
  labels?: AlertBindingLabelCondition[];
};

export type AlertBindingTarget = {
  app: string;
  form_uuid: string;
  message_template?: string;
};

export type AlertBindingField = {
  field: string;
  label?: string;
  label_en?: string;
  type: string;
  path?: string | string[];
  value?: unknown;
  value_template?: string;
  template?: string;
  default?: unknown;
  required?: boolean;
  action?: string;
};

export type AlertBindingEventSpec = {
  action?: string;
  fields?: string[];
};

export type AlertBindingEvents = {
  fired?: AlertBindingEventSpec;
  resolved?: AlertBindingEventSpec;
};

export type AlertBindingDisplayColumn = {
  column_key: string;
  field?: string;
  label_zh?: string;
  label_en?: string;
  render?: string;
  position?: number;
};

export type AlertBindingDisplay = {
  federation_kind?: 'external_alert' | 'itsm_ticket' | '';
  path_prefix?: string;
  columns?: AlertBindingDisplayColumn[];
};

/** Definition object shared by drafts, versions and the Morse preview call. */
export type AlertBindingDefinition = {
  match?: AlertBindingMatch;
  target?: AlertBindingTarget;
  fields?: AlertBindingField[];
  events?: AlertBindingEvents;
  display?: AlertBindingDisplay;
};

export type AlertBindingView = {
  key: string;
  name: string;
  enabled: boolean;
  priority: number;
  active_version: number;
  updated_at: string;
};

export type AlertBindingVersion = {
  version: number;
  published_by: number;
  published_at: string;
  definition?: AlertBindingDefinition;
};

export type AlertBindingDetail = AlertBindingView & {
  draft: AlertBindingDefinition | null;
  definition: AlertBindingDefinition | null;
  versions: AlertBindingVersion[];
};

export type AlertBindingCreateInput = {
  key: string;
  name: string;
  enabled: boolean;
  priority: number;
  draft: AlertBindingDefinition;
};

export type AlertBindingUpdateInput = {
  name?: string;
  enabled?: boolean;
  priority?: number;
  draft?: AlertBindingDefinition;
};

export type AlertBindingPublishResult = {
  key: string;
  version: number;
};

export type AlertBindingRollbackResult = {
  key: string;
  active_version: number;
};

export type AlertBindingCapabilities = {
  apps: string[];
  templates: string[];
  field_types: string[];
  timestamp_actions: string[];
};

export type AlertBindingPreviewAlertError =
  | string
  | { field?: string; reason?: string };

export type AlertBindingPreviewResultItem = {
  alert_index: number;
  fingerprint: string;
  matched: boolean;
  form_data_json: string;
  errors: AlertBindingPreviewAlertError[];
};

export type AlertBindingPreviewResult = {
  results: AlertBindingPreviewResultItem[];
  warnings: string[];
};

export type AlertBindingTestSendResultItem = {
  alert_id?: string;
  form_instance_id?: string;
  notify_status?: string;
  binding_key?: string;
  binding_version?: number;
  status?: string;
  reason?: string;
};

export type AlertBindingTestSendResult = {
  binding_key: string;
  binding_version: number;
  results: AlertBindingTestSendResultItem[];
};

function keyPath(key: string): string {
  return encodeURIComponent(key);
}

export function listAlertBindings() {
  return request<{ items: AlertBindingView[]; total: number }>('GET', '/alert-bindings');
}

export function getAlertBinding(key: string) {
  return request<AlertBindingDetail>('GET', `/alert-bindings/${keyPath(key)}`);
}

export function createAlertBinding(input: AlertBindingCreateInput) {
  return request<AlertBindingView>('POST', '/alert-bindings', input);
}

export function updateAlertBinding(key: string, input: AlertBindingUpdateInput) {
  return request<AlertBindingView>('PUT', `/alert-bindings/${keyPath(key)}`, input);
}

export function deleteAlertBinding(key: string) {
  return request<void>('DELETE', `/alert-bindings/${keyPath(key)}`);
}

export function publishAlertBinding(key: string) {
  return request<AlertBindingPublishResult>('POST', `/alert-bindings/${keyPath(key)}/publish`);
}

export function listAlertBindingVersions(key: string) {
  return request<{ items: AlertBindingVersion[]; total: number }>(
    'GET',
    `/alert-bindings/${keyPath(key)}/versions`,
  );
}

export function getAlertBindingVersion(key: string, version: number) {
  return request<AlertBindingVersion>(
    'GET',
    `/alert-bindings/${keyPath(key)}/versions/${version}`,
  );
}

export function rollbackAlertBinding(key: string, version: number) {
  return request<AlertBindingRollbackResult>(
    'POST',
    `/alert-bindings/${keyPath(key)}/rollback`,
    { version },
  );
}

export function previewAlertBinding(binding: AlertBindingDefinition, payload: unknown) {
  return request<AlertBindingPreviewResult>('POST', '/alert-bindings/preview', {
    binding,
    payload,
  });
}

export function testSendAlertBinding(key: string, payload: unknown) {
  return request<AlertBindingTestSendResult>(
    'POST',
    `/alert-bindings/${keyPath(key)}/test-send`,
    { payload },
  );
}

export function getAlertBindingCapabilities() {
  return request<AlertBindingCapabilities>('GET', '/alert-bindings/capabilities');
}

export type YidaFormField = {
  field: string;
  label: string;
  alias?: string | null;
  component_name?: string | null;
  parent_id?: string | null;
  type?: string;
};

export type AlertSampleSource = {
  kind: string;
  id: string;
  name: string;
  connection_id?: number;
};

export type AlertSampleSourcesResponse = {
  items: AlertSampleSource[];
  total: number;
};

export type AlertSamplePayloadResult = {
  source: AlertSampleSource;
  fetched_at: string;
  alert_count: number;
  total_alert_count: number;
  truncated: number;
  payload: unknown;
};

export function listAlertBindingSampleSources() {
  return request<AlertSampleSourcesResponse>('GET', '/alert-bindings/sample-sources');
}

export function fetchAlertBindingSamplePayload(input: {
  source: string;
  connection_id?: number;
  receiver?: string;
}) {
  return request<AlertSamplePayloadResult>('POST', '/alert-bindings/sample-payload', input);
}

export type YidaFormFieldsResponse = {
  form_uuid: string;
  fields: YidaFormField[];
};

export function getAlertBindingFormFields(formUuid: string) {
  return request<YidaFormFieldsResponse>(
    'GET',
    `/alert-bindings/forms/${encodeURIComponent(formUuid)}/fields`,
  );
}
