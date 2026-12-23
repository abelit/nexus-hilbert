import { http, HttpResponse } from 'msw';
import { expect, it } from 'vitest';

import { server } from '@/test/msw-server';

import {
  getQualityFindings,
  getQualityHistory,
  getQualityReport,
  recordQualitySnapshot,
  type QualityReport,
} from './quality';

const report: QualityReport = {
  generated_at: '2026-12-24T10:00:00Z',
  models: 4,
  instances: 10,
  relations: 3,
  hosts: { total: 2, with_value: 2, missing: 0 },
  platforms: { total: 1, with_value: 1, missing: 0 },
  clusters: { total: 1, with_value: 1, missing: 0 },
  service_instances: { total: 2, with_host: 1, missing_host: 1 },
  relation_quality: {
    total: 3,
    orphan_endpoints: 0,
    orphan_relation_type: 0,
    self_loops: 0,
    missing_evidence: 0,
    legacy_evidence: 0,
    missing_observed_at: 0,
  },
  identity: { total: 2, stale: 0 },
};

it('reads the current report, history and threshold findings', async () => {
  server.use(
    http.get('/api/v1/cmdb/quality', () => HttpResponse.json(report)),
    http.get('/api/v1/cmdb/quality/history', ({ request }) => {
      expect(new URL(request.url).searchParams.get('limit')).toBe('5');
      return HttpResponse.json({
        items: [{ id: 1, created_at: '2026-12-24T10:00:00Z', report }],
        total: 1,
      });
    }),
    http.get('/api/v1/cmdb/quality/findings', ({ request }) => {
      expect(new URL(request.url).searchParams.get('max_host_missing_ratio')).toBe('0.2');
      return HttpResponse.json({
        generated_at: '2026-12-24T10:00:00Z',
        thresholds: {
          max_host_missing_ratio: 0.2, max_platform_missing_ratio: 0.1,
          max_cluster_missing_ratio: 0.1, max_governance_missing_ratio: 0.2,
          max_service_instance_host_missing_ratio: 0.2, max_relation_orphan_ratio: 0.01,
          max_relation_missing_evidence_ratio: 0.5, max_identity_stale_ratio: 0.1,
          max_lifecycle_missing_ratio: 0.2,
        },
        findings: [],
        total: 0,
      });
    }),
  );

  expect(await getQualityReport()).toEqual(report);
  expect(await getQualityHistory(5)).toEqual([{ id: 1, created_at: '2026-12-24T10:00:00Z', report }]);
  expect((await getQualityFindings({ max_host_missing_ratio: 0.2 })).total).toBe(0);
});

it('records one snapshot with an empty body and returns the persisted point', async () => {
  let called = false;
  server.use(
    http.post('/api/v1/cmdb/quality/snapshots', async ({ request }) => {
      called = true;
      expect(await request.text()).toBe('');
      return HttpResponse.json({ id: 8, created_at: '2026-12-24T10:05:00Z', report });
    }),
  );

  const saved = await recordQualitySnapshot();
  expect(called).toBe(true);
  expect(saved.id).toBe(8);
  expect(saved.created_at).toBe('2026-12-24T10:05:00Z');
});
