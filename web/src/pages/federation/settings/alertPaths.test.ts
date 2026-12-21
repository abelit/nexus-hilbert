import { describe, expect, it } from 'vitest';
import { extractAlertPaths } from './alertPaths';

describe('extractAlertPaths', () => {
  it('extracts nested label and annotation paths from webhook payload', () => {
    const payload = JSON.stringify({
      receiver: 'r',
      alerts: [
        {
          status: 'firing',
          fingerprint: 'fp1',
          startsAt: '2026-01-01T00:00:00Z',
          labels: { alertname: 'HighCPU', severity: 'critical' },
          annotations: { title: 'hello' },
        },
      ],
    });
    expect(extractAlertPaths(payload)).toEqual([
      'annotations.title',
      'fingerprint',
      'labels.alertname',
      'labels.severity',
      'startsAt',
      'status',
    ]);
  });

  it('returns empty for invalid JSON or empty input', () => {
    expect(extractAlertPaths('')).toEqual([]);
    expect(extractAlertPaths('{bad')).toEqual([]);
  });
});
