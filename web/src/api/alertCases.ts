import { request } from './client';

export type CasePriority = 'P0' | 'P1' | 'P2' | 'P3' | 'P4';
export type CaseStatus = 'open' | 'acknowledged' | 'observing' | 'pending_close' | 'closed' | 'merged';

export type AlertCase = {
  id: number;
  scope: string;
  status: CaseStatus | string;
  priority: CasePriority | string;
  peak_priority: CasePriority | string;
  priority_pending_review: boolean;
  anchor: string;
  fault_family: string;
  max_active_severity: string;
  peak_severity: string;
  member_count: number;
  owner_user_id?: number | null;
  started_at: string;
  first_member_at: string;
  last_changed_at: string;
  recovered_at?: string | null;
  closed_at?: string | null;
  row_version: number;
};

export type AlertCaseMember = {
  episode_id: number;
  rule_name: string;
  display_name: string;
  severity: string;
  state: string;
  start_sec: number;
  start_nsec: number;
  end_sec?: number | null;
  observed_count: number;
  last_observed_at: string;
};

export type AlertCaseEvent = {
  id: number;
  case_id: number;
  seq: number;
  event_type: string;
  actor_type: string;
  actor_id?: number | null;
  payload?: unknown;
  occurred_at: string;
};

export type AlertCaseResourceMatch = {
  episode_id: number;
  role: string;
  revision: string;
  status: string;
  entity_type?: string;
  source_system?: string;
  source_id?: string;
  ci_id?: number | null;
  canonical_key?: string;
  confidence?: number | null;
  observed_at?: string | null;
  stale_at?: string | null;
  policy_version?: string;
};

export type AlertCaseDetail = {
  case: AlertCase;
  members: AlertCaseMember[];
  events: AlertCaseEvent[];
  resources?: AlertCaseResourceMatch[];
};

export type AlertCaseListResult = {
  items: AlertCase[];
  total: number;
  page: number;
  page_size: number;
};

export function listAlertCases(params: {
  status?: string;
  priority?: string;
  page?: number;
  pageSize?: number;
}) {
  const qs = new URLSearchParams();
  if (params.status) qs.set('status', params.status);
  if (params.priority) qs.set('priority', params.priority);
  if (params.page) qs.set('page', String(params.page));
  if (params.pageSize) qs.set('page_size', String(params.pageSize));
  const suffix = qs.toString() ? `?${qs.toString()}` : '';
  return request<AlertCaseListResult>('GET', `/alert-cases${suffix}`);
}

export function getAlertCase(id: number) {
  return request<AlertCaseDetail>('GET', `/alert-cases/${id}`);
}

export type AlertCaseReport = {
  id: number;
  case_id: number;
  analysis_version: number;
  run_no: number;
  kind: string;
  status: string;
  status_reason?: string;
  summary?: string;
  root_cause?: string;
  affected_window?: string;
  findings_md?: string;
  evidence?: unknown;
  evidence_check?: unknown;
  tool_call_count: number;
  created_at: string;
  ready_at?: string;
};

export function listAlertCaseReports(caseId: number) {
  return request<{ items: AlertCaseReport[]; total: number }>('GET', `/alert-cases/${caseId}/reports`);
}

export function generateAlertCaseReport(caseId: number) {
  return request<AlertCaseReport>('POST', `/alert-cases/${caseId}/reports`, {});
}

export function claimAlertCase(id: number, expectedVersion: number) {
  return request<AlertCase>('POST', `/alert-cases/${id}/claim`, {
    expected_version: expectedVersion,
  });
}

export function adjustAlertCasePriority(
  id: number,
  priority: CasePriority,
  reason: string,
  expectedVersion: number
) {
  return request<AlertCase>('POST', `/alert-cases/${id}/priority`, {
    priority,
    reason,
    expected_version: expectedVersion,
  });
}

export function closeAlertCase(id: number, reason: string, expectedVersion: number) {
  return request<AlertCase>('POST', `/alert-cases/${id}/close`, {
    reason,
    expected_version: expectedVersion,
  });
}

export type CaseMergePreview = {
  target_id: number;
  source_id: number;
  target_members: number;
  source_members: number;
  moved_episode_ids: number[];
  target_priority: string;
};

export type CaseSplitPreview = {
  case_id: number;
  selected_episode_ids: number[];
  remaining_episode_ids: number[];
  new_priority: string;
  remaining_priority: string;
};

export function previewMergeCase(targetId: number, sourceId: number) {
  return request<CaseMergePreview>('POST', `/alert-cases/${targetId}/merge-preview`, {
    source_case_id: sourceId,
  });
}

export function mergeAlertCases(
  targetId: number,
  sourceId: number,
  reason: string,
  targetVersion: number,
  sourceVersion: number
) {
  return request<AlertCase>('POST', `/alert-cases/${targetId}/merge`, {
    source_case_id: sourceId,
    reason,
    expected_version: targetVersion,
    source_version: sourceVersion,
  });
}

export function previewSplitCase(caseId: number, episodeIds: number[]) {
  return request<CaseSplitPreview>('POST', `/alert-cases/${caseId}/split-preview`, {
    episode_ids: episodeIds,
  });
}

export function splitAlertCase(
  caseId: number,
  episodeIds: number[],
  reason: string,
  expectedVersion: number
) {
  return request<AlertCase>('POST', `/alert-cases/${caseId}/split`, {
    episode_ids: episodeIds,
    reason,
    expected_version: expectedVersion,
  });
}

export function beginCaseObservation(caseId: number, expectedVersion: number) {
  return request<AlertCase>('POST', `/alert-cases/${caseId}/observe`, {
    expected_version: expectedVersion,
  });
}

export function markCasePendingClose(caseId: number, expectedVersion: number) {
  return request<AlertCase>('POST', `/alert-cases/${caseId}/pending-close`, {
    expected_version: expectedVersion,
  });
}

export type AlertCasePostmortem = {
  case_id: number;
  root_cause_status: string;
  conclusion: string;
  actual_impact?: string;
  actions?: unknown;
  prevention?: unknown;
  merge_correct?: boolean | null;
  ai_useful?: boolean | null;
  evidence_gaps?: string;
  created_at: string;
  updated_at: string;
};

export type AlertCasePostmortemInput = {
  root_cause_status: string;
  conclusion: string;
  actual_impact?: string;
  actions?: unknown;
  prevention?: unknown;
  merge_correct?: boolean | null;
  ai_useful?: boolean | null;
  evidence_gaps?: string;
};

export function getCasePostmortem(caseId: number) {
  return request<AlertCasePostmortem>('GET', `/alert-cases/${caseId}/postmortem`);
}

export function upsertCasePostmortem(caseId: number, input: AlertCasePostmortemInput) {
  return request<AlertCasePostmortem>('POST', `/alert-cases/${caseId}/postmortem`, input);
}

export function generateAlertCaseAIReport(caseId: number) {
  return request<AlertCaseReport>('POST', `/alert-cases/${caseId}/ai-reports`, {});
}
