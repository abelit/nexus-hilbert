import { describe, expect, it } from 'vitest';

import {
  ALERT_SEVERITY_FILTER_ORDER,
  ALERT_SEVERITY_ORDER,
  highestSeverity,
  normalizeSeverity,
  severityAtLeast,
  severityColor,
  severityDotClass,
  severityLabel,
  severityOptions,
  severityRank,
  severityTone,
  severityVisual,
} from './alertSeverity';

const zh = (zhText: string, _en: string) => zhText;
const en = (_zh: string, enText: string) => enText;

describe('alertSeverity contract', () => {
  it('keeps the single ascending ladder', () => {
    expect([...ALERT_SEVERITY_ORDER]).toEqual(['info', 'warning', 'important', 'critical', 'disaster']);
    expect([...ALERT_SEVERITY_FILTER_ORDER]).toEqual(['disaster', 'critical', 'important', 'warning', 'info']);
  });

  it('normalizes five levels and only the reviewed legacy aliases', () => {
    expect(normalizeSeverity('info')).toBe('info');
    expect(normalizeSeverity(' WARNING ')).toBe('warning');
    expect(normalizeSeverity('Important')).toBe('important');
    expect(normalizeSeverity('critical')).toBe('critical');
    expect(normalizeSeverity('DISASTER')).toBe('disaster');
    expect(normalizeSeverity('error')).toBe('important');
    expect(normalizeSeverity(' HIGH ')).toBe('important');
    expect(normalizeSeverity('none')).toBeNull();
    expect(normalizeSeverity('warn')).toBeNull();
    expect(normalizeSeverity('bogus')).toBeNull();
    expect(normalizeSeverity('')).toBeNull();
    expect(normalizeSeverity(undefined)).toBeNull();
  });

  it('ranks and compares on the five-level ladder, not proto numbers or strings', () => {
    expect(severityRank('info')).toBe(0);
    expect(severityRank('warning')).toBe(1);
    expect(severityRank('important')).toBe(2);
    expect(severityRank('critical')).toBe(3);
    expect(severityRank('disaster')).toBe(4);
    expect(severityRank('error')).toBe(2);
    expect(severityRank('high')).toBe(2);
    expect(severityRank('none')).toBeNull();
    expect(severityRank('bogus')).toBeNull();

    expect(severityAtLeast('disaster', 'critical')).toBe(true);
    expect(severityAtLeast('critical', 'critical')).toBe(true);
    expect(severityAtLeast('important', 'critical')).toBe(false);
    expect(severityAtLeast('important', 'warning')).toBe(true);
    expect(severityAtLeast('error', 'warning')).toBe(true);
    expect(severityAtLeast('bogus', 'warning')).toBe(false);
    expect(severityAtLeast('bogus', '')).toBe(true);
    expect(severityAtLeast('bogus', 'not-a-level')).toBe(true);
  });

  it('builds five localized filter options in high-to-low order without none', () => {
    expect(severityOptions(zh)).toEqual([
      { value: 'disaster', label: '灾难' },
      { value: 'critical', label: '严重' },
      { value: 'important', label: '重要' },
      { value: 'warning', label: '一般' },
      { value: 'info', label: '信息' },
    ]);
    expect(severityOptions(en).map((o) => o.label)).toEqual([
      'Disaster',
      'Critical',
      'Important',
      'Warning',
      'Info',
    ]);
  });

  it('labels known, aliased and unknown values without downgrading unknown to info', () => {
    expect(severityLabel('disaster', zh)).toBe('灾难');
    expect(severityLabel('critical', zh)).toBe('严重');
    expect(severityLabel('important', zh)).toBe('重要');
    expect(severityLabel('warning', zh)).toBe('一般');
    expect(severityLabel('info', zh)).toBe('信息');
    expect(severityLabel('error', zh)).toBe('重要');
    expect(severityLabel('high', en)).toBe('Important');
    expect(severityLabel('mystery', zh)).toBe('mystery');
    expect(severityLabel('', zh)).toBe('未知');
    expect(severityLabel('', en)).toBe('Unknown');
  });

  it('maps five levels to distinct styles and keeps unknown neutral', () => {
    expect(severityTone('disaster')).toBe('danger');
    expect(severityTone('critical')).toBe('danger');
    expect(severityTone('important')).toBe('warning');
    expect(severityTone('warning')).toBe('warning');
    expect(severityTone('info')).toBe('info');
    expect(severityTone('error')).toBe('warning');
    expect(severityTone('bogus')).toBeUndefined();
    expect(severityTone('none')).toBeUndefined();

    const dots = new Set(
      [...ALERT_SEVERITY_ORDER].map((sev) => severityDotClass(sev)),
    );
    expect(dots.size).toBe(5);
    expect(severityDotClass('bogus')).toBe('bg-zinc-600');
    expect(severityVisual('disaster').badgeClass).not.toBe(severityVisual('critical').badgeClass);
    expect(severityVisual('important').badgeClass).not.toBe(severityVisual('warning').badgeClass);
    expect(severityVisual('bogus').tone).toBe('default');

    const colors = new Set([...ALERT_SEVERITY_ORDER].map((sev) => severityColor(sev)));
    expect(colors.size).toBe(5);
    expect(severityColor('bogus')).toBe('#71717a');
  });

  it('picks the highest known severity and preserves raw when all are unknown', () => {
    expect(highestSeverity(['warning', 'disaster', 'info'])).toBe('disaster');
    expect(highestSeverity(['error', 'critical'])).toBe('critical');
    expect(highestSeverity(['important', 'warning'])).toBe('important');
    expect(highestSeverity(['bogus', 'warning'])).toBe('warning');
    expect(highestSeverity(['bogus'])).toBe('bogus');
    expect(highestSeverity([])).toBe('');
  });
});
