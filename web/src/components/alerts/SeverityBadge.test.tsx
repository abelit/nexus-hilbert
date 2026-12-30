import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { SeverityBadge } from './SeverityBadge';

afterEach(() => localStorage.clear());

describe('SeverityBadge', () => {
  it('renders localized five-level labels with the raw code in title/aria', () => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    render(
      <div>
        <SeverityBadge severity="disaster" />
        <SeverityBadge severity="critical" />
        <SeverityBadge severity="important" />
        <SeverityBadge severity="warning" />
        <SeverityBadge severity="info" />
      </div>,
    );
    for (const [label, code] of [
      ['灾难', 'disaster'],
      ['严重', 'critical'],
      ['重要', 'important'],
      ['一般', 'warning'],
      ['信息', 'info'],
    ]) {
      const el = screen.getByText(label);
      expect(el).toHaveAttribute('data-severity', code);
      expect(el).toHaveAttribute('data-canonical-severity', code);
      expect(el).toHaveAttribute('title', `severity: ${code}`);
      expect(el).toHaveAttribute('aria-label', `级别: ${label} (${code})`);
    }
  });

  it('maps legacy aliases to important and preserves the raw code in title', () => {
    localStorage.setItem('nexus-hilbert-locale', 'en-US');
    render(<SeverityBadge severity="error" />);
    const el = screen.getByText('Important');
    expect(el).toHaveAttribute('data-severity', 'error');
    expect(el).toHaveAttribute('data-canonical-severity', 'important');
    expect(el).toHaveAttribute('title', 'severity: error → important');
  });

  it('keeps unknown values raw and neutral instead of showing info', () => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    render(<SeverityBadge severity="mystery" />);
    const el = screen.getByText('mystery');
    expect(el).toHaveAttribute('data-tone', 'default');
    expect(el).not.toHaveTextContent('信息');
    expect(screen.queryByText('信息')).not.toBeInTheDocument();
  });
});
