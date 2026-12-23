// CMDB data-quality read model: current snapshot, persisted trend history,
// threshold findings, and the admin action that records a new trend point.
//
// The backend returns snake_case DTOs under /api/v1/cmdb/quality*; this module
// mirrors those shapes and goes through the shared CMDB HTTP client so auth,
// locale and 401 refresh behavior stay uniform with the other CMDB pages.

import { cmdbGet, cmdbPost, type ListResponse, type Query } from './http';

export type CategoryCoverage = {
  total: number;
  with_value: number;
  missing: number;
  values?: Record<string, number>;
};

export type ServiceInstanceQuality = {
  total: number;
  with_host: number;
  missing_host: number;
};

export type RelationQuality = {
  total: number;
  by_type?: Record<string, number>;
  orphan_endpoints: number;
  orphan_relation_type: number;
  self_loops: number;
  missing_evidence: number;
  legacy_evidence: number;
  missing_observed_at: number;
};

export type IdentityQuality = {
  total: number;
  by_state?: Record<string, number>;
  stale: number;
  projection_outcomes?: Record<string, number>;
};

export type QualityReport = {
  generated_at: string;
  models: number;
  instances: number;
  relations: number;
  hosts: CategoryCoverage;
  platforms: CategoryCoverage;
  clusters: CategoryCoverage;
  service_instances: ServiceInstanceQuality;
  governance?: Record<string, CategoryCoverage>;
  relation_quality: RelationQuality;
  identity: IdentityQuality;
  lifecycle?: Record<string, number>;
};

export type QualityThresholds = {
  max_host_missing_ratio: number;
  max_platform_missing_ratio: number;
  max_cluster_missing_ratio: number;
  max_governance_missing_ratio: number;
  max_service_instance_host_missing_ratio: number;
  max_relation_orphan_ratio: number;
  max_relation_missing_evidence_ratio: number;
  max_identity_stale_ratio: number;
  max_lifecycle_missing_ratio: number;
};

export type QualityFinding = {
  code: string;
  severity: 'warning' | 'critical' | string;
  metric: string;
  subject?: string;
  observed: number;
  threshold: number;
  message: string;
};

export type QualityFindingsReport = {
  generated_at: string;
  thresholds: QualityThresholds;
  findings: QualityFinding[];
  total: number;
};

export type QualitySnapshotView = {
  id: number;
  created_at: string;
  report: QualityReport;
};

export function getQualityReport(): Promise<QualityReport> {
  return cmdbGet<QualityReport>('/quality');
}

export async function getQualityHistory(limit = 20): Promise<QualitySnapshotView[]> {
  const got = await cmdbGet<ListResponse<QualitySnapshotView>>('/quality/history', { limit });
  return got.items ?? [];
}

export function getQualityFindings(thresholds?: Partial<QualityThresholds>): Promise<QualityFindingsReport> {
  return cmdbGet<QualityFindingsReport>('/quality/findings', thresholds as Query | undefined);
}

export function recordQualitySnapshot(): Promise<QualitySnapshotView> {
  return cmdbPost<QualitySnapshotView>('/quality/snapshots');
}
