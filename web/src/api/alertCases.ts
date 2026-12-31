import { request } from './client';

function newCaseWriteKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}-${Math.random().toString(36).slice(2)}`;
}

function caseWriteOptions() {
  return { headers: { 'Idempotency-Key': newCaseWriteKey() } };
}

export type CasePriority = 'P0' | 'P1' | 'P2' | 'P3' | 'P4';
export type CaseStatus = 'open' | 'acknowledged' | 'observing' | 'pending_close' | 'closed' | 'merged';

export type AlertCase = {
  id: number;
  scope: string;
  status: CaseStatus | string;
  priority: CasePriority | string;
  peak_priority: CasePriority | string;
  priority_pending_review: boolean;
  investigation_strategy?: string;
  priority_manual?: string;
  priority_manual_until?: string | null;
  priority_manual_reason?: string;
  priority_downgrade_candidate?: string;
  priority_downgrade_since?: string | null;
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

export type AlertCasePriorityEvidence = {
  policy_version?: string;
  business_consistency?: 'consistent' | 'conflicting' | 'unknown' | string;
  production_target?: boolean;
  core_target?: boolean;
  key_production_target?: boolean;
  core_business_all_paths_down?: boolean;
  independent_observation_corroborated?: boolean;
  commander_confirmed?: boolean;
  important_production_interrupted?: boolean;
  core_service_severe_degradation?: boolean;
  important_service_degraded?: boolean;
  critical_redundancy_lost?: boolean;
  critical_resource_recent_risk?: boolean;
  low_risk_verified?: boolean;
  no_current_business_impact?: boolean;
  sufficient_handling_window?: boolean;
  scoped_local_anomaly?: boolean;
  isolated_test_instance?: boolean;
  evidence_at?: string;
  evidence_valid_until?: string;
  evidence_refs?: string[];
  reason?: string;
  confirm_downgrade?: boolean;
  expected_version?: number;
};

export type AlertCasePriorityAssessment = {
  id: number;
  case_id: number;
  case_version: number;
  policy_version: string;
  evidence_state: string;
  matched_rule: string;
  suggested_priority: string;
  applied_priority: string;
  pending_review: boolean;
  manual_override: boolean;
  manual_priority?: string;
  reason?: string;
  occurred_at: string;
};

export type AlertCasePriorityEvaluation = {
  case_id: number;
  case?: AlertCase;
  policy_version: string;
  evidence_state: string;
  evidence_sufficient: boolean;
  matched_rule: string;
  suggested_priority: string;
  applied_priority: string;
  pending_review: boolean;
  manual_override: boolean;
  evidence_refs?: string[];
  case_version: number;
  occurred_at: string;
};

export type AlertCaseDetail = {
  case: AlertCase;
  members: AlertCaseMember[];
  events: AlertCaseEvent[];
  resources?: AlertCaseResourceMatch[];
  priority_assessments?: AlertCasePriorityAssessment[];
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

export type AlertCaseEvidenceSource = {
  id: string;
  tool_call_id?: string;
  session_id?: string;
  tool: string;
  state: string;
  reason?: string;
  target?: string;
  started_at?: string;
  ended_at?: string;
  data_start?: string;
  data_end?: string;
  result_index?: number;
};

export type AlertCaseEvidenceCheck = {
  version?: number;
  status?: string;
  root_cause?: {
    source_ids?: string[];
    status?: string;
    issues?: string[];
  };
  sources?: AlertCaseEvidenceSource[];
  issues?: string[];
};

export type AlertCaseReport = {
  id: number;
  case_id: number;
  analysis_version: number;
  run_no: number;
  case_version?: number;
  frozen_context?: unknown;
  frozen_permissions?: unknown;
  superseded_at?: string | null;
  superseded_reason?: string;
  kind: string;
  trigger?: string;
  status: string;
  status_reason?: string;
  summary?: string;
  root_cause?: string;
  affected_window?: string;
  findings_md?: string;
  evidence?: Array<{
    summary?: string;
    source_ids?: string[];
    issues?: string[];
  }>;
  evidence_check?: AlertCaseEvidenceCheck;
  tool_call_count: number;
  created_at: string;
  ready_at?: string;
};

export type AlertCaseEvidenceDetail = {
  source: {
    id: string;
    tool_call_id: string;
    session_id: string;
    tool: string;
    state: string;
    reason?: string;
    target?: string;
    started_at: string;
    ended_at?: string;
    data_start?: string;
    data_end?: string;
    result_index?: number;
  };
  arguments: string;
  result: string;
  error?: string;
  truncated: boolean;
};

export function getAlertCaseReportEvidence(caseId: number, reportId: number, sourceId: string) {
  return request<AlertCaseEvidenceDetail>(
    'GET',
    `/alert-cases/${caseId}/reports/${reportId}/evidence/${encodeURIComponent(sourceId)}`
  );
}

export function listAlertCaseReports(caseId: number) {
  return request<{ items: AlertCaseReport[]; total: number }>('GET', `/alert-cases/${caseId}/reports`);
}

export function generateAlertCaseReport(caseId: number) {
  return request<AlertCaseReport>('POST', `/alert-cases/${caseId}/reports`, {}, caseWriteOptions());
}

export function claimAlertCase(id: number, expectedVersion: number) {
  return request<AlertCase>(
    'POST',
    `/alert-cases/${id}/claim`,
    { expected_version: expectedVersion },
    caseWriteOptions()
  );
}

export function adjustAlertCasePriority(
  id: number,
  priority: CasePriority,
  reason: string,
  expectedVersion: number
) {
  return request<AlertCase>(
    'POST',
    `/alert-cases/${id}/priority`,
    { priority, reason, expected_version: expectedVersion },
    caseWriteOptions()
  );
}

export function evaluateAlertCasePriority(
  id: number,
  evidence: AlertCasePriorityEvidence
) {
  return request<AlertCasePriorityEvaluation>('POST', `/alert-cases/${id}/priority/evaluate`, evidence, caseWriteOptions());
}

export function closeAlertCase(id: number, reason: string, expectedVersion: number) {
  return request<AlertCase>(
    'POST',
    `/alert-cases/${id}/close`,
    { reason, expected_version: expectedVersion },
    caseWriteOptions()
  );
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
  return request<AlertCase>(
    'POST',
    `/alert-cases/${targetId}/merge`,
    {
      source_case_id: sourceId,
      reason,
      expected_version: targetVersion,
      source_version: sourceVersion,
    },
    caseWriteOptions()
  );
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
  return request<AlertCase>(
    'POST',
    `/alert-cases/${caseId}/split`,
    { episode_ids: episodeIds, reason, expected_version: expectedVersion },
    caseWriteOptions()
  );
}

export function beginCaseObservation(caseId: number, expectedVersion: number) {
  return request<AlertCase>(
    'POST',
    `/alert-cases/${caseId}/observe`,
    { expected_version: expectedVersion },
    caseWriteOptions()
  );
}

export function markCasePendingClose(caseId: number, expectedVersion: number) {
  return request<AlertCase>(
    'POST',
    `/alert-cases/${caseId}/pending-close`,
    { expected_version: expectedVersion },
    caseWriteOptions()
  );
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
  return request<AlertCasePostmortem>('POST', `/alert-cases/${caseId}/postmortem`, input, caseWriteOptions());
}

export function generateAlertCaseAIReport(caseId: number) {
  return request<AlertCaseReport>('POST', `/alert-cases/${caseId}/ai-reports`, {}, caseWriteOptions());
}

export type AlertCaseRecoveryPolicy = {
  id: number;
  domain_id: string;
  service_key: string;
  policy_version: string;
  require_availability_probe: boolean;
  require_critical_transaction: boolean;
  max_error_rate?: number | null;
  max_latency_ms?: number | null;
  availability_query?: string;
  availability_min_value?: number | null;
  error_rate_query?: string;
  latency_query?: string;
  window_seconds: number;
  enabled: boolean;
  updated_at: string;
};

export type AlertCaseRecoveryPolicyInput = {
  domain_id?: string;
  policy_version?: string;
  require_availability_probe: boolean;
  require_critical_transaction: boolean;
  max_error_rate?: number | null;
  max_latency_ms?: number | null;
  availability_query?: string;
  availability_min_value?: number | null;
  error_rate_query?: string;
  latency_query?: string;
  window_seconds?: number;
  enabled?: boolean;
};

export type AlertCaseRecoveryCheck = {
  id: number;
  case_id: number;
  check_type: string;
  target?: string;
  status: string;
  source: string;
  policy_version: string;
  summary?: string;
  evidence_ref?: string;
  error_rate?: number | null;
  latency_ms?: number | null;
  observed_at: string;
  valid_until?: string | null;
  created_by?: number | null;
  created_at: string;
};

export type AlertCaseRecoveryCheckInput = {
  check_type: string;
  target?: string;
  status: string;
  source?: string;
  policy_version?: string;
  summary?: string;
  evidence_ref?: string;
  error_rate?: number | null;
  latency_ms?: number | null;
  observed_at?: string;
  valid_until?: string | null;
};

export function listAlertCaseRecoveryChecks(caseId: number) {
  return request<{ items: AlertCaseRecoveryCheck[]; total: number }>(
    'GET',
    `/alert-cases/${caseId}/recovery-checks`
  );
}

export function createAlertCaseRecoveryCheck(caseId: number, input: AlertCaseRecoveryCheckInput) {
  return request<AlertCaseRecoveryCheck>(
    'POST',
    `/alert-cases/${caseId}/recovery-checks`,
    input,
    caseWriteOptions()
  );
}

export function listAlertCaseRecoveryPolicies() {
  return request<{ items: AlertCaseRecoveryPolicy[]; total: number }>('GET', '/alert-cases/recovery-policies');
}

export function upsertAlertCaseRecoveryPolicy(serviceKey: string, input: AlertCaseRecoveryPolicyInput) {
  return request<AlertCaseRecoveryPolicy>(
    'PUT',
    `/alert-cases/recovery-policies/${encodeURIComponent(serviceKey)}`,
    input
  );
}

export type AlertCaseReportFeedback = {
  id: number;
  case_id: number;
  report_id: number;
  feedback: string;
  reason: string;
  actor_id?: number | null;
  created_at: string;
};

export type AlertCaseReportFeedbackInput = {
  report_id: number;
  feedback: 'accepted' | 'rejected' | 'partial' | 'unknown' | string;
  reason: string;
};

export function listAlertCaseReportFeedbacks(caseId: number, reportId?: number) {
  const qs = reportId ? `?report_id=${reportId}` : '';
  return request<{ items: AlertCaseReportFeedback[]; total: number }>(
    'GET',
    `/alert-cases/${caseId}/feedback${qs}`
  );
}

export function submitAlertCaseReportFeedback(caseId: number, input: AlertCaseReportFeedbackInput) {
  return request<AlertCaseReportFeedback>(
    'POST',
    `/alert-cases/${caseId}/feedback`,
    input,
    caseWriteOptions()
  );
}
