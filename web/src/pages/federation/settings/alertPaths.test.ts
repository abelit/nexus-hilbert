import { describe, expect, it } from 'vitest';
import {
  buildAlertFieldOptions,
  extractAlertPaths,
  filterAlertPayload,
  formatSampleValue,
  parseAlertSample,
  resolveSamplePath,
} from './alertPaths';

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

describe('alert field options and sample values', () => {
  it('offers standard and common fields even without a sample payload', () => {
    const options = buildAlertFieldOptions('');
    const paths = options.map((option) => option.path);
    expect(paths).toEqual(
      expect.arrayContaining([
        'labels.alertname',
        'labels.severity',
        'annotations.title',
        'annotations.summary',
        'annotations.description',
        'status',
        'fingerprint',
        'startsAt',
        'endsAt',
        '.',
      ]),
    );
    expect(options.every((option) => option.hasSample === false)).toBe(true);
    expect(options.find((option) => option.path === 'labels.severity')?.group).toBe('labels');
    expect(options.find((option) => option.path === 'annotations.title')?.group).toBe('annotations');
    expect(options.find((option) => option.path === 'status')?.group).toBe('system');
  });

  it('extracts sample values, groups and whole-alert access', () => {
    const payload = JSON.stringify({
      alerts: [
        {
          status: 'firing',
          fingerprint: 'fp-1',
          labels: { alertname: 'HighCPU', severity: 'critical' },
          annotations: { title: 'CPU high' },
          startsAt: '2026-01-01T00:00:00Z',
          extra: { owner: 'team-a' },
        },
      ],
    });
    const options = buildAlertFieldOptions(payload);
    expect(options.find((option) => option.path === 'labels.severity')).toMatchObject({
      group: 'labels',
      hasSample: true,
      sampleValue: 'critical',
    });
    expect(options.find((option) => option.path === 'annotations.title')?.sampleValue).toBe('CPU high');
    expect(options.find((option) => option.path === 'extra.owner')).toMatchObject({
      group: 'other',
      hasSample: true,
      sampleValue: 'team-a',
    });
    expect(options.find((option) => option.path === '.')).toMatchObject({
      group: 'system',
      hasSample: true,
    });
  });

  it('resolves sample paths, whole-alert path and invalid payloads', () => {
    const payload = JSON.stringify({
      alerts: [{ status: 'firing', labels: { severity: 'critical' }, items: [{ name: 'a' }] }],
    });
    expect(resolveSamplePath(payload, 'status')).toEqual({
      validPayload: true,
      found: true,
      value: 'firing',
    });
    expect(resolveSamplePath(payload, 'labels.severity')).toEqual({
      validPayload: true,
      found: true,
      value: 'critical',
    });
    const whole = resolveSamplePath(payload, '.');
    expect(whole.validPayload).toBe(true);
    expect(whole.found).toBe(true);
    expect(whole.value).toMatchObject({ status: 'firing' });
    expect(resolveSamplePath(payload, 'labels.missing')).toEqual({
      validPayload: true,
      found: false,
      value: undefined,
    });
    expect(resolveSamplePath('{bad', 'status')).toEqual({
      validPayload: false,
      found: false,
      value: undefined,
    });
  });

  it('formats sample values compactly', () => {
    expect(formatSampleValue('critical')).toBe('critical');
    expect(formatSampleValue(null)).toBe('null');
    expect(formatSampleValue({ a: 1 })).toBe('{"a":1}');
    expect(formatSampleValue('abcdef', 4)).toBe('abc…');
  });
});


describe('alert selection helpers', () => {
  it('keeps original alert indices and filters selected alerts', () => {
    const payload = JSON.stringify({
      receiver: 'r',
      alerts: [
        { labels: { alertname: 'First' }, fingerprint: 'fp1' },
        { labels: { alertname: 'Second' }, fingerprint: 'fp2' },
        { labels: { alertname: 'Third' }, fingerprint: 'fp3' },
      ],
    });
    const parsed = parseAlertSample(payload);
    expect(parsed?.entries.map((entry) => entry.index)).toEqual([0, 1, 2]);
    expect(parsed?.entries[1].alert).toMatchObject({ fingerprint: 'fp2' });

    const filtered = JSON.parse(filterAlertPayload(payload, [1]));
    expect(filtered.receiver).toBe('r');
    expect(filtered.alerts).toEqual([
      { labels: { alertname: 'Second' }, fingerprint: 'fp2' },
    ]);

    // Selecting every alert preserves the original payload text.
    expect(filterAlertPayload(payload, [0, 1, 2])).toBe(payload);
    expect(filterAlertPayload(payload, [])).toBe(JSON.stringify({ ...JSON.parse(payload), alerts: [] }, null, 2));
    expect(filterAlertPayload('{bad', [0])).toBe('{bad');
  });
});
